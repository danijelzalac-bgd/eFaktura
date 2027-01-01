package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pripremi(t *testing.T) {
	t.Helper()
	folder = t.TempDir()
	sada = func() time.Time { return time.Date(2027, 1, 20, 12, 0, 0, 0, time.Local) }
	if err := otvoriBazu(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	m(t, upisiPostavku(db, "firma", `{"naziv":"Test d.o.o.","pib":"100000049","mb":"12345678","adresa":"Glavna 1","ptt":"21000","mesto":"Novi Sad","racun":"`+racun("160", "123456")+`","pdv":true}`))
	_, err := db.Exec(`INSERT INTO partneri(id,naziv,pib,mb,adresa,ptt,mesto) VALUES(1,'Kupac & Sin "Š"','100000065','87654321','Ulica 2','11000','Beograd'),(2,'Dobavljač','100000082','11111111','X','1','Y');
		INSERT INTO artikli(id,sifra,naziv,jm,cena,kat,roba) VALUES(1,'1','Cement','kom',10000000,'S20',1),(2,'2','Ugradnja','sat',5000000,'S10',0)`)
	m(t, err)
}
func racun(b, s string) string {
	x := b + strings.Repeat("0", 13-len(s)) + s
	return b + "-" + s + "-" + fmt.Sprintf("%02d", 98-mod97(x+"00"))
}
func m(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func pi(x int64) *int64 { return &x }
func nov(t *testing.T, d *dokument) int64 {
	t.Helper()
	m(t, transakcija(func(x *sql.Tx) error {
		if e := sacuvajDok(x, d); e != nil {
			return e
		}
		return proknjizi(x, d.ID)
	}))
	return d.ID
}
func jednako(t *testing.T, ime string, a, b int64) {
	t.Helper()
	if a != b {
		t.Errorf("%s: dobijeno %d, očekivano %d", ime, a, b)
	}
}
func konto(t *testing.T, k string) int64 {
	n, err := broj(db, "SELECT SUM(dug-pot) FROM knjizenja WHERE konto=?", k)
	m(t, err)
	return n
}
func ravnoteza(t *testing.T) {
	t.Helper()
	n, err := broj(db, "SELECT SUM(dug-pot) FROM knjizenja")
	m(t, err)
	jednako(t, "ravnoteža", n, 0)
	v, err := broj(db, "SELECT SUM(vrednost) FROM kretanja")
	m(t, err)
	jednako(t, "zalihe = konto 1320", konto(t, "1320"), v)
}
func nabavka(t *testing.T, br string, kol, cena int64) int64 {
	return nov(t, &dokument{Vrsta: "UFK", Broj: br, Datum: "2027-01-05", PartnerID: pi(2), Odbitak: true, Stavke: []stavka{{ArtikalID: pi(1), Naziv: "Cement", JM: "kom", Kol: kol, Cena: cena, Kat: "S20"}}})
}
func faktura(t *testing.T, kol int64) int64 {
	return nov(t, &dokument{Vrsta: "FAK", Datum: "2027-01-10", Rok: "2027-01-15", PartnerID: pi(1), Napomena: "Hvala <b>&</b>", Stavke: []stavka{
		{ArtikalID: pi(1), Naziv: "Cement", JM: "kom", Kol: kol, Cena: 10000000, Rabat: 1000, Kat: "S20"}, {ArtikalID: pi(2), Naziv: "Ugradnja", JM: "sat", Kol: 1500, Cena: 5000000, Kat: "S10"}}})
}

func TestKontrolniBrojevi(t *testing.T) {
	if !pibOK("100002887") || !pibOK("101134702") || pibOK("100002888") || pibOK("12345") { // NIS? i Telekom/EPS tip PIB-a: poznati ispravni
		t.Log("provera stvarnih PIB-ova nije prosla")
		t.Fail()
	}
	if racun18("845-0000000404849-87") != "845000000040484987" { // primer iz uputstva NBS
		t.Error("račun iz NBS primera")
	}
	if racun18("845-404849-88") != "" {
		t.Error("pogrešan kontrolni broj prošao")
	}
	if p := pozivNaBroj("20271"); mod97(p[2:]+p[:2]) != 1 {
		t.Error("model 97", p)
	}
}

func TestZaokruzivanje(t *testing.T) {
	// 3 x 0,335 = 1,005 -> 1,01; PDV na zbir, ne po stavci
	s := []stavka{{Kol: 3000, Cena: 3350, Kat: "S20"}, {Kol: 1000, Cena: 1200, Kat: "S20"}, {Kol: 1000, Cena: 1200, Kat: "S20"}}
	z := saberi(s, nil, nil)
	jednako(t, "stavka", s[0].Osnovica, 101)
	jednako(t, "osnovica", z.Osnovica, 125)
	jednako(t, "pdv", z.PDV, 25)
	if dinara(-123456789) != "-1.234.567,89" || dinara(5) != "0,05" {
		t.Error(dinara(-123456789), dinara(5))
	}
}

func TestTokIKnjizenje(t *testing.T) {
	pripremi(t)
	nabavka(t, "A1", 10000, 6000000) // 10 x 600
	nabavka(t, "A2", 10000, 8000000) // 10 x 800, prosek 700
	f := faktura(t, 4000)            // 4 x 1000 -10% = 3600 + 750
	d, err := ucitajDok(db, f)
	m(t, err)
	if d.Broj != "1/2027" {
		t.Error("broj", d.Broj)
	}
	jednako(t, "osnovica", d.Zbir.Osnovica, 435000)
	jednako(t, "pdv", d.Zbir.PDV, 72000+7500)
	jednako(t, "kupac", konto(t, "2040"), 514500)
	jednako(t, "nabavna vrednost", konto(t, "5010"), 280000)
	jednako(t, "zaliha", konto(t, "1320"), 1400000-280000)
	jednako(t, "pdv20", konto(t, "4700"), -72000)
	ravnoteza(t)
	// odobrenje sa povratom 1 kom
	var ko int64
	m(t, transakcija(func(x *sql.Tx) (e error) { ko, e = kopiraj(x, f, "KO"); return }))
	k, _ := ucitajDok(db, ko)
	k.Stavke = k.Stavke[:1]
	k.Stavke[0].Kol = 1000
	nov(t, k)
	jednako(t, "zaliha posle povrata", konto(t, "1320"), 1400000-210000)
	d, _ = ucitajDok(db, f)
	jednako(t, "otvoreno", d.Otvoreno, 514500-108000)
	ravnoteza(t)
	// uplate
	up := func(iz int64) error {
		return transakcija(func(x *sql.Tx) error {
			return upisiUplatu(x, &uplata{Datum: "2027-01-12", Smer: "U", Nacin: "banka", DokID: &f, Iznos: iz})
		})
	}
	if up(500000) == nil {
		t.Error("preplata prošla")
	}
	m(t, up(406500))
	jednako(t, "kupac zatvoren", konto(t, "2040"), 0)
	// storno placene fakture ne sme
	if transakcija(func(x *sql.Tx) error { return storniraj(x, f, "2027-01-20") }) == nil {
		t.Error("storno plaćene fakture prošao")
	}
	// previse robe
	if e := transakcija(func(x *sql.Tx) error {
		q := &dokument{Vrsta: "FAK", Datum: "2027-01-11", PartnerID: pi(1), Stavke: []stavka{{ArtikalID: pi(1), Naziv: "Cement", JM: "kom", Kol: 99000, Cena: 1, Kat: "S20"}}}
		if e := sacuvajDok(x, q); e != nil {
			return e
		}
		return proknjizi(x, q.ID)
	}); e == nil {
		t.Error("prodaja u minus prošla")
	}
	// storno druge fakture vraca sve na nulu i ne pravi rupu u brojevima
	pre := konto(t, "1320")
	f2 := faktura(t, 3000)
	m(t, transakcija(func(x *sql.Tx) error { return storniraj(x, f2, "2027-01-20") }))
	jednako(t, "zaliha posle storna", konto(t, "1320"), pre)
	d3, _ := ucitajDok(db, faktura(t, 1000))
	if d3.Broj != "3/2027" {
		t.Error("broj posle storna", d3.Broj)
	}
	ravnoteza(t)
	for _, i := range []string{"kif", "kuf", "pdv", "kpo", "otvorene", "partner", "lager", "artikal", "blagajna", "bilans", "konto", "dnevnik"} {
		z, err := napraviIzvestaj(i, url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}, "id": {map[string]string{"partner": "1", "artikal": "1", "konto": "2040"}[i]}})
		if err != nil {
			t.Error(i, err)
		} else if len(z.Redovi) == 0 && i != "blagajna" {
			t.Error(i, "prazan")
		}
	}
	// PDV iz knjiga mora da se slaze sa glavnom knjigom
	kif, _ := napraviIzvestaj("kif", url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}})
	jednako(t, "KIF 20% = konto 4700", kif.Zbir["p20"].(int64), -konto(t, "4700"))
	kuf, _ := napraviIzvestaj("kuf", url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}})
	jednako(t, "KUF 20% = konto 2700", kuf.Zbir["p20"].(int64), konto(t, "2700"))
}

func TestBezOdbitkaIObrnuto(t *testing.T) {
	pripremi(t)
	nov(t, &dokument{Vrsta: "UFK", Broj: "N1", Datum: "2027-01-05", PartnerID: pi(2), Odbitak: false, Konto: "5510", Stavke: []stavka{
		{Naziv: "a", JM: "kom", Kol: 1000, Cena: 333300, Kat: "S20"}, {ArtikalID: pi(1), Naziv: "Cement", JM: "kom", Kol: 3000, Cena: 111100, Kat: "S20"}}})
	jednako(t, "nema odbitka", konto(t, "2700"), 0)
	jednako(t, "sve u trošak i zalihu", konto(t, "5510")+konto(t, "1320"), -konto(t, "4350"))
	ravnoteza(t)
	nov(t, &dokument{Vrsta: "UFK", Broj: "N2", Datum: "2027-01-05", PartnerID: pi(2), Odbitak: true, Stavke: []stavka{{Naziv: "radovi", JM: "kom", Kol: 1000, Cena: 100000000, Kat: "AE20", Razlog: "PDV-RS-10-2-3"}}})
	jednako(t, "AE ulaz", konto(t, "2700"), 200000)
	jednako(t, "AE izlaz", konto(t, "4700"), -200000)
	z, err := napraviIzvestaj("pdv", url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}})
	m(t, err)
	jednako(t, "PDV za uplatu", z.Redovi[len(z.Redovi)-1]["pdv"].(int64), 0)
	ravnoteza(t)
}

func TestIPS(t *testing.T) {
	pripremi(t)
	nabavka(t, "A", 10000, 6000000)
	d, _ := ucitajDok(db, faktura(t, 1000))
	q := ipsQR(d, d.Zbir.Ukupno)
	if !strings.HasPrefix(q, "K:PR|V:01|C:1|R:160") || !strings.Contains(q, "|I:RSD1905,00|SF:221|") || !strings.Contains(q, "|RO:97") {
		t.Error(q)
	}
}

func TestUBLiUvoz(t *testing.T) {
	pripremi(t)
	nabavka(t, "A", 10000, 6000000)
	f := faktura(t, 1000)
	d, _ := ucitajDok(db, f)
	x, err := napraviUBL(db, d)
	m(t, err)
	var ko int64
	m(t, transakcija(func(q *sql.Tx) (e error) { ko, e = kopiraj(q, f, "KO"); return }))
	k, _ := ucitajDok(db, ko)
	nov(t, k)
	k, _ = ucitajDok(db, ko)
	y, err := napraviUBL(db, k)
	m(t, err)
	ae := nov(t, &dokument{Vrsta: "FAK", Datum: "2027-01-10", PartnerID: pi(1), Stavke: []stavka{{Naziv: "Radovi", JM: "m2", Kol: 1000, Cena: 100000, Kat: "AE20", Razlog: "PDV-RS-10-2-3"}}})
	a, _ := ucitajDok(db, ae)
	w, err := napraviUBL(db, a)
	m(t, err)
	if p := os.Getenv("EF_XML"); p != "" {
		os.WriteFile(p+"/faktura.xml", x, 0o644)
		os.WriteFile(p+"/odobrenje.xml", y, 0o644)
		os.WriteFile(p+"/ae20.xml", w, 0o644)
	}
	// ista faktura, gledano iz ugla kupca
	m(t, upisiPostavku(db, "firma", `{"naziv":"Kupac","pib":"100000065","mb":"87654321","mesto":"Beograd","pdv":true}`))
	omot := append([]byte(`<env:DocumentEnvelope xmlns:env="urn:eFaktura:MinFinrs:envelop:schema"><env:DocumentBody>`), bytes.TrimPrefix(x, []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"))...)
	omot = append(omot, []byte(`</env:DocumentBody></env:DocumentEnvelope>`)...)
	var n int64
	m(t, transakcija(func(q *sql.Tx) (e error) { n, e = uvezi(q, omot, 77, "New", "demo"); return }))
	u, _ := ucitajDok(db, n)
	jednako(t, "uvoz ukupno", u.Zbir.Ukupno, d.Zbir.Ukupno)
	if strings.Contains(u.Napomena, "PAŽNJA") || u.Broj != d.Broj {
		t.Error(u.Broj, u.Napomena)
	}
	if transakcija(func(q *sql.Tx) error { _, e := uvezi(q, x, 0, "", ""); return e }) == nil {
		t.Error("duplikat prošao")
	}
}

type lazni func(*http.Request) (*http.Response, error)

func (f lazni) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func odg(k int, t string) (*http.Response, error) {
	return &http.Response{StatusCode: k, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(t))}, nil
}

func TestSEF(t *testing.T) {
	pripremi(t)
	nabavka(t, "A", 10000, 6000000)
	f := faktura(t, 1000)
	zk, err := zakljucaj("tajna") // na Windows-u prolazi kroz pravi DPAPI
	m(t, err)
	m(t, upisiPostavku(db, "sef_kljuc_demo", zk))
	stari := sefKlijent.Transport
	defer func() { sefKlijent.Transport = stari }()
	var zahtevi []string
	prekid := true
	sefKlijent.Transport = lazni(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "demoefaktura.mfin.gov.rs" || r.Header.Get("ApiKey") != "tajna" {
			t.Error("pogrešan zahtev", r.URL)
		}
		zahtevi = append(zahtevi, r.URL.Query().Get("requestId"))
		if prekid {
			return nil, io.ErrUnexpectedEOF
		}
		return odg(200, `{"InvoiceId":5,"PurchaseInvoiceId":6,"SalesInvoiceId":9007199254740993}`)
	})
	if posaljiSEF(context.Background(), f, false) == nil {
		t.Fatal("prekid nije prijavljen")
	}
	prekid = false
	m(t, posaljiSEF(context.Background(), f, false))
	if len(zahtevi) != 2 || zahtevi[0] != zahtevi[1] || zahtevi[0] == "" {
		t.Error("requestId nije isti posle prekida", zahtevi)
	}
	d, _ := ucitajDok(db, f)
	jednako(t, "sef id", d.SefID, 9007199254740993)
	if posaljiSEF(context.Background(), f, false) == nil {
		t.Error("dvostruko slanje prošlo")
	}
	// odbijanje: dokument ostaje slobodan za novo slanje
	g := faktura(t, 1000)
	sefKlijent.Transport = lazni(func(r *http.Request) (*http.Response, error) { return odg(400, `{"Message":"Lose"}`) })
	if e := posaljiSEF(context.Background(), g, false); e == nil || !strings.Contains(e.Error(), "Lose") {
		t.Error(e)
	}
	d, _ = ucitajDok(db, g)
	if d.SefStatus != "" || d.SefZahtev != "" {
		t.Error("ostao trag odbijenog slanja")
	}
}

func TestZastitaIKopije(t *testing.T) {
	pripremi(t)
	zeton, adresa = "abc", "127.0.0.1:1"
	r := ruter()
	z := func(met, put, host string, kol, zag bool, telo string) *httptest.ResponseRecorder {
		q := httptest.NewRequest(met, put, strings.NewReader(telo))
		q.Host = host
		if kol {
			q.AddCookie(&http.Cookie{Name: "ef", Value: "abc"})
		}
		if zag {
			q.Header.Set("X-EF", "1")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		return w
	}
	for i, x := range []struct {
		w *httptest.ResponseRecorder
		k int
	}{{z("GET", "/api/partneri", "zlo.com", true, true, ""), 403}, {z("GET", "/api/partneri", adresa, false, true, ""), 403}, {z("POST", "/api/ugasi", adresa, true, false, ""), 403}, {z("GET", "/api/partneri", adresa, true, false, ""), 200}, {z("GET", "/?t=abc", adresa, false, false, ""), 200}} {
		if x.w.Code != x.k {
			t.Error(i, x.w.Code, x.w.Body.String())
		}
	}
	i, err := napraviKopiju("rucna-1.db")
	m(t, err)
	_, _ = db.Exec("DELETE FROM partneri")
	if w := z("POST", "/api/vrati?ime="+i, adresa, true, true, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	n, _ := broj(db, "SELECT COUNT(*) FROM partneri")
	jednako(t, "partneri posle vraćanja", n, 2)
	if vratiKopiju("..\\podaci\\efaktura.db") == nil {
		t.Error("putanja van foldera prošla")
	}
	m(t, dnevnaKopija())
	nabavka(t, "A", 10000, 6000000)
	f := faktura(t, 1000)
	w := z("GET", fmt.Sprintf("/stampa/%d", f), adresa, true, false, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "data:image/png") || strings.Contains(w.Body.String(), "<b>&</b>") || !strings.Contains(w.Body.String(), "</html>") {
		t.Error("štampa")
	}
	var j map[string]any
	if json.Unmarshal(z("GET", "/api/pregled", adresa, true, false, "").Body.Bytes(), &j) != nil || j["greska"] != nil {
		t.Error(j)
	}
}

func TestDrive(t *testing.T) {
	pripremi(t)
	g := t.TempDir()
	m(t, proveriDriveFolder(g))
	if proveriDriveFolder(filepath.Join(folder, "podaci")) == nil || proveriDriveFolder(filepath.Join(g, "nema")) == nil {
		t.Error("loš folder prošao")
	}
	m(t, upisiPostavku(db, "drive_folder", g))
	tudj := filepath.Join(g, "eFaktura kopije")
	m(t, os.MkdirAll(tudj, 0o700))
	for _, x := range []string{"eFaktura-100000049-deadbeef-2026-01-01-000000.db", "slika.jpg"} {
		m(t, os.WriteFile(filepath.Join(tudj, x), []byte("x"), 0o600))
	}
	rad := func(ocek bool) {
		t.Helper()
		ok, err := kopijaNaDrive(false, true)
		m(t, err)
		if ok != ocek {
			t.Errorf("kopija napravljena=%v, očekivano %v", ok, ocek)
		}
	}
	sat := time.Date(2027, 1, 20, 12, 0, 0, 0, time.Local)
	sada = func() time.Time { return sat }
	pomeri := func() { sat = sat.Add(driveRazmak) }
	nase := func() []string {
		l, _ := filepath.Glob(filepath.Join(tudj, "eFaktura-100000049-"+postavka(db, "baza_id")+"-*.db"))
		return l
	}
	rad(true)
	pomeri()
	rad(false) // nema promena, nema kopije
	prva := nase()[0]
	_, err := db.Exec("UPDATE partneri SET mesto='Niš' WHERE id=1")
	m(t, err)
	rad(true)
	if l := nase(); len(l) != 1 || l[0] == prva {
		t.Error("stara kopija nije obrisana", l)
	}
	if l, _ := os.ReadDir(tudj); len(l) != 3 {
		t.Error("obrisan je tuđ fajl ili je ostao privremeni", l)
	}
	// Drive nedostupan: greska se pamti, a kad se vrati, kopija se pravi i bez novih promena
	m(t, os.Rename(g, g+"x"))
	pomeri()
	_, _ = db.Exec("UPDATE partneri SET mesto='Bor' WHERE id=1")
	if _, err := kopijaNaDrive(false, true); err == nil || citajDrive().Greska == "" {
		t.Error("greška nije prijavljena")
	}
	m(t, os.Rename(g+"x", g))
	if len(nase()) != 1 {
		t.Error("stara kopija izgubljena pri grešci")
	}
	rad(true)
	_, _ = db.Exec("DELETE FROM partneri")
	m(t, vratiSaDrive(filepath.Base(nase()[0])))
	if x, _ := ucitajPartnera(db, 1); x.Mesto != "Bor" {
		t.Error("vraćanje sa Drive-a", x.Mesto)
	}
}
