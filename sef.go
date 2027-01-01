package main

// sef.go - veza sa Sistemom elektronskih faktura preko javnog API-ja.

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var sefAdrese = map[string]string{"demo": "https://demoefaktura.mfin.gov.rs", "produkcija": "https://efaktura.mfin.gov.rs"}
var sefKlijent = &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var sefBrava sync.Mutex

func okruzenje(u upit) string {
	if postavka(u, "sef_okr") == "produkcija" {
		return "produkcija"
	}
	return "demo"
}

type sefOdbio struct {
	kod int
	msg string
}

func (e sefOdbio) Error() string { return e.msg }

func sefPoziv(ctx context.Context, okr, metod, put string, q url.Values, telo []byte, tip string) ([]byte, error) {
	kljuc, err := otkljucaj(postavka(db, "sef_kljuc_"+okr))
	if err != nil {
		return nil, greska("API ključ ne može da se pročita na ovom računaru. Unesi ga ponovo u podešavanjima.")
	}
	if kljuc == "" {
		return nil, greska("API ključ za okruženje „%s“ nije unet. Dodaj ga u Podešavanja, SEF.", okr)
	}
	a := sefAdrese[okr] + "/api/publicApi/" + put
	if len(q) > 0 {
		a += "?" + q.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, metod, a, bytes.NewReader(telo))
	if err != nil {
		return nil, err
	}
	r.Header.Set("ApiKey", kljuc)
	r.Header.Set("Accept", "*/*")
	if tip != "" {
		r.Header.Set("Content-Type", tip)
	}
	o, err := sefKlijent.Do(r)
	if err != nil {
		return nil, fmt.Errorf("veza sa SEF-om nije uspela: %w", err)
	}
	defer o.Body.Close()
	b, err := io.ReadAll(io.LimitReader(o.Body, 50<<20))
	if err != nil {
		return nil, fmt.Errorf("prekid veze sa SEF-om: %w", err)
	}
	if o.StatusCode >= 300 {
		t := strings.TrimSpace(string(b))
		if len(t) > 1500 {
			t = t[:1500]
		}
		switch o.StatusCode {
		case 401, 403:
			t = "API ključ nije prihvaćen. Proveri da li je ključ za okruženje „" + okr + "“. " + t
		case 429:
			t = "Previše zahteva. Sačekaj malo pa pokušaj ponovo."
		}
		return nil, sefOdbio{o.StatusCode, fmt.Sprintf("SEF je vratio grešku %d. %s", o.StatusCode, t)}
	}
	return b, nil
}

func jsonPolja(b []byte) map[string]any { // kljucevi malim slovima, jer se velicina slova razlikuje po verzijama API-ja
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	m := map[string]any{}
	if d.Decode(&m) != nil {
		return map[string]any{}
	}
	o := map[string]any{}
	for k, v := range m {
		o[strings.ToLower(k)] = v
	}
	return o
}
func ceo(v any) int64 {
	if n, ok := v.(json.Number); ok {
		x, _ := n.Int64()
		return x
	}
	return 0
}

// posaljiSEF: identifikator zahteva se upisuje pre slanja. Ako veza pukne, ponovno slanje koristi isti
// identifikator, pa SEF ne moze da napravi istu fakturu dva puta.
func posaljiSEF(ctx context.Context, id int64, cir bool) error {
	sefBrava.Lock()
	defer sefBrava.Unlock()
	d, err := ucitajDok(db, id)
	if err != nil {
		return err
	}
	if d.Status != "proknjizen" {
		return greska("Na SEF može da se pošalje samo proknjižen dokument.")
	}
	if d.SefID != 0 {
		return greska("Dokument je već poslat na SEF (ID %d).", d.SefID)
	}
	okr := okruzenje(db)
	if d.SefZahtev != "" && d.SefOkr != okr {
		return greska("Prethodno slanje na „%s“ nije potvrđeno. Vrati to okruženje i pošalji ponovo.", d.SefOkr)
	}
	if d.Vrsta == "KO" && d.RefID != nil {
		r, err := ucitajDok(db, *d.RefID)
		if err != nil {
			return err
		}
		if r.SefID != 0 && r.SefOkr != okr {
			return greska("Faktura %s je poslata na „%s“, pa i odobrenje mora tamo.", r.Broj, r.SefOkr)
		}
	}
	x, err := napraviUBL(db, d)
	if err != nil {
		return err
	}
	zah := d.SefZahtev
	if zah == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		zah = hex.EncodeToString(b)
	}
	if _, err := db.Exec("UPDATE dokumenti SET sef_zahtev=?,sef_okr=?,sef_status='Nepotvrđeno',xml=? WHERE id=?", zah, okr, string(x), id); err != nil {
		return err
	}
	c := "No"
	if cir {
		c = "Yes"
	}
	b, err := sefPoziv(ctx, okr, "POST", "sales-invoice/ubl", url.Values{"requestId": {zah}, "sendToCir": {c}}, x, "application/xml")
	if err != nil {
		var od sefOdbio
		var por poruka
		if (errors.As(err, &od) && od.kod < 500 && od.kod != 408) || errors.As(err, &por) {
			// SEF je sigurno odbio (ili zahtev nije ni poslat): dokument nije na SEF-u
			_, _ = db.Exec("UPDATE dokumenti SET sef_zahtev='',sef_okr='',sef_status='',xml='' WHERE id=?", id)
			return err
		}
		return greska("%v. Nije sigurno da li je faktura stigla. Pošalji ponovo, duplikat neće nastati.", err)
	}
	m := jsonPolja(b)
	sid := ceo(m["salesinvoiceid"])
	if sid == 0 {
		sid = ceo(m["invoiceid"])
	}
	if sid == 0 {
		return greska("SEF je odgovorio bez ID-a fakture. Proveri na portalu pre ponovnog slanja.")
	}
	_, err = db.Exec("UPDATE dokumenti SET sef_id=?,sef_status='Poslato' WHERE id=?", sid, id)
	return err
}

func ulazni(d *dokument) bool { return d.Vrsta == "UFK" || d.Vrsta == "UKO" }

func osveziSEF(ctx context.Context, id int64) (string, error) {
	d, err := ucitajDok(db, id)
	if err != nil {
		return "", err
	}
	if d.SefID == 0 {
		return "", greska("Dokument nije na SEF-u.")
	}
	put := "sales-invoice"
	if ulazni(d) {
		put = "purchase-invoice"
	}
	b, err := sefPoziv(ctx, d.SefOkr, "GET", put, url.Values{"invoiceId": {fmt.Sprint(d.SefID)}}, nil, "")
	if err != nil {
		return "", err
	}
	s, _ := jsonPolja(b)["status"].(string)
	if s == "" {
		return "", greska("SEF nije vratio status.")
	}
	_, err = db.Exec("UPDATE dokumenti SET sef_status=? WHERE id=?", s, id)
	return s, err
}

// stornoSEF otkazuje (jos neposlatu) ili stornira fakturu na SEF-u
func stornoSEF(ctx context.Context, d *dokument, komentar string) error {
	st, err := osveziSEF(ctx, d.ID)
	if err != nil {
		return err
	}
	switch strings.ToLower(st) {
	case "storno", "cancelled", "canceled":
		return nil
	}
	put, t := "sales-invoice/storno", map[string]any{"invoiceId": d.SefID, "stornoComment": komentar}
	switch strings.ToLower(strings.ReplaceAll(st, " ", "")) {
	case "draft", "new", "senderror", "mistake":
		put, t = "sales-invoice/cancel", map[string]any{"invoiceId": d.SefID, "cancelComments": komentar}
	}
	b, _ := json.Marshal(t)
	if _, err = sefPoziv(ctx, d.SefOkr, "POST", put, nil, b, "application/json"); err != nil {
		return err
	}
	_, err = db.Exec("UPDATE dokumenti SET sef_status='Storno' WHERE id=?", d.ID)
	return err
}

func odgovorSEF(ctx context.Context, id int64, prihvati bool, komentar string) error {
	d, err := ucitajDok(db, id)
	if err != nil {
		return err
	}
	if !ulazni(d) || d.SefID == 0 {
		return greska("Ovo nije ulazna faktura sa SEF-a.")
	}
	if !prihvati && strings.TrimSpace(komentar) == "" {
		return greska("Za odbijanje je obavezan komentar.")
	}
	b, _ := json.Marshal(map[string]any{"invoiceId": d.SefID, "accepted": prihvati, "comment": komentar})
	o, err := sefPoziv(ctx, d.SefOkr, "POST", "purchase-invoice/acceptRejectPurchaseInvoice", nil, b, "application/json")
	if err != nil {
		return err
	}
	m := jsonPolja(o)
	if ok, ima := m["success"].(bool); ima && !ok {
		return greska("SEF nije prihvatio odgovor: %v", m["message"])
	}
	s := "Approved"
	if !prihvati {
		s = "Rejected"
	}
	_, err = db.Exec("UPDATE dokumenti SET sef_status=? WHERE id=?", s, id)
	return err
}

// preuzmiSEF skida ulazne fakture kao nacrte. Period se deli na delove do 30 dana.
func preuzmiSEF(ctx context.Context, od, do string) (red, error) {
	a, e1 := time.Parse("2006-01-02", od)
	z, e2 := time.Parse("2006-01-02", do)
	if e1 != nil || e2 != nil || z.Before(a) || z.Sub(a) > 370*24*time.Hour {
		return nil, greska("Izaberi ispravan period, najviše godinu dana.")
	}
	okr := okruzenje(db)
	novih, preskoceno, greske := 0, 0, []string{}
	for ; !a.After(z); a = a.AddDate(0, 0, 30) {
		kraj := a.AddDate(0, 0, 29)
		if kraj.After(z) {
			kraj = z
		}
		for _, st := range []string{"New", "Seen", "ReNotified", "Approved"} {
			b, err := sefPoziv(ctx, okr, "POST", "purchase-invoice/ids", url.Values{"status": {st}, "dateFrom": {a.Format("2006-01-02") + "T00:00:00"}, "dateTo": {kraj.Format("2006-01-02") + "T23:59:59"}}, nil, "")
			if err != nil {
				return nil, err
			}
			ids, _ := jsonPolja(b)["purchaseinvoiceids"].([]any)
			for _, v := range ids {
				id := ceo(v)
				if id == 0 {
					continue
				}
				if n, err := broj(db, "SELECT COUNT(*) FROM dokumenti WHERE sef_id=? AND sef_okr=? AND vrsta IN('UFK','UKO')", id, okr); err != nil {
					return nil, err
				} else if n > 0 {
					preskoceno++
					continue
				}
				select { // SEF ogranicava broj poziva u sekundi
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(400 * time.Millisecond):
				}
				x, err := sefPoziv(ctx, okr, "GET", "purchase-invoice/xml", url.Values{"invoiceId": {fmt.Sprint(id)}}, nil, "")
				if err == nil {
					err = transakcija(func(tx *sql.Tx) error { _, e := uvezi(tx, x, id, st, okr); return e })
				}
				if err != nil {
					greske = append(greske, fmt.Sprintf("SEF ID %d: %v", id, err))
					continue
				}
				novih++
			}
		}
	}
	return red{"novih": novih, "preskoceno": preskoceno, "greske": greske}, nil
}
