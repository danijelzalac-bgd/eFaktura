package main

// dokumenti.go - nacrti, knjizenje, storno, zalihe i uplate.
//
// Vrste: PON predracun, FAK faktura, OTP otpremnica, KO knjizno odobrenje,
//        AVR avansni racun, UFK ulazna faktura, UKO ulazno knjizno odobrenje, KOR korekcija zaliha.
// Nacrt moze da se menja i brise. Proknjizen dokument je zakljucan i ponistava se samo stornom.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var vrste = map[string]string{"PON": "Predračun", "FAK": "Faktura", "AVR": "Avansni račun", "OTP": "Otpremnica", "KO": "Knjižno odobrenje", "UFK": "Ulazna faktura", "UKO": "Ulazno knjižno odobrenje", "KOR": "Korekcija zaliha"}

type dokument struct {
	ID         int64    `json:"id"`
	Vrsta      string   `json:"vrsta"`
	Broj       string   `json:"broj"`
	Datum      string   `json:"datum"`
	Promet     string   `json:"promet"`
	Rok        string   `json:"rok"`
	PartnerID  *int64   `json:"partner_id"`
	Status     string   `json:"status"`
	Napomena   string   `json:"napomena"`
	Mesto      string   `json:"mesto"`
	RefID      *int64   `json:"ref_id"`
	Konto      string   `json:"konto"`
	Odbitak    bool     `json:"odbitak"`
	Vraca      bool     `json:"vraca"`
	Porudzbina string   `json:"porudzbina"`
	Ugovor     string   `json:"ugovor"`
	Pdv20Fix   *int64   `json:"pdv20_fix"`
	Pdv10Fix   *int64   `json:"pdv10_fix"`
	Poziv      string   `json:"poziv"`
	Storno     string   `json:"storno_datum"`
	SefID      int64    `json:"sef_id"`
	SefStatus  string   `json:"sef_status"`
	SefZahtev  string   `json:"sef_zahtev"`
	SefOkr     string   `json:"sef_okr"`
	ImaXML     bool     `json:"ima_xml"`
	Stavke     []stavka `json:"stavke"`
	Zbir       zbir     `json:"zbir"`
	Snimak     *snimak  `json:"snimak"`
	RefBroj    string   `json:"ref_broj"`
	RefDatum   string   `json:"ref_datum"`
	Otvoreno   int64    `json:"otvoreno"`
	Avans      int64    `json:"avans"`
	Avansi     []avans  `json:"avansi"`
}

type firma struct {
	Naziv   string `json:"naziv"`
	PIB     string `json:"pib"`
	MB      string `json:"mb"`
	JBKJS   string `json:"jbkjs"`
	Adresa  string `json:"adresa"`
	PTT     string `json:"ptt"`
	Mesto   string `json:"mesto"`
	Email   string `json:"email"`
	Telefon string `json:"telefon"`
	Racun   string `json:"racun"`
	PDV     bool   `json:"pdv"`
}

// snimak cuva podatke firme i partnera u trenutku knjizenja, da stara faktura ostane ista
type snimak struct {
	Firma   firma `json:"firma"`
	Partner firma `json:"partner"`
}

func mojaFirma(u upit) firma {
	var f firma
	_ = json.Unmarshal([]byte(postavka(u, "firma")), &f)
	return f
}

func ucitajPartnera(u upit, id int64) (firma, error) {
	var f firma
	err := u.QueryRow("SELECT naziv,pib,mb,jbkjs,adresa,ptt,mesto,email,telefon,racun,pdv FROM partneri WHERE id=?", id).
		Scan(&f.Naziv, &f.PIB, &f.MB, &f.JBKJS, &f.Adresa, &f.PTT, &f.Mesto, &f.Email, &f.Telefon, &f.Racun, &f.PDV)
	if err == sql.ErrNoRows {
		return f, greska("Partner nije pronađen.")
	}
	return f, err
}

func datumOK(s string) bool { _, e := time.Parse("2006-01-02", s); return e == nil }

func ucitajDok(u upit, id int64) (*dokument, error) {
	d, err := ucitajDokOsnovno(u, id)
	if err == nil {
		err = ucitajAvanse(u, d)
	}
	return d, err
}

func ucitajDokOsnovno(u upit, id int64) (*dokument, error) {
	d := &dokument{}
	var sn, xml string
	err := u.QueryRow(`SELECT id,vrsta,broj,datum,promet,rok,partner_id,status,napomena,mesto,ref_id,konto,odbitak,vraca,porudzbina,ugovor,
		pdv20_fix,pdv10_fix,poziv,storno_datum,sef_id,sef_status,sef_zahtev,sef_okr,xml,snimak FROM dokumenti WHERE id=?`, id).
		Scan(&d.ID, &d.Vrsta, &d.Broj, &d.Datum, &d.Promet, &d.Rok, &d.PartnerID, &d.Status, &d.Napomena, &d.Mesto, &d.RefID, &d.Konto, &d.Odbitak, &d.Vraca,
			&d.Porudzbina, &d.Ugovor, &d.Pdv20Fix, &d.Pdv10Fix, &d.Poziv, &d.Storno, &d.SefID, &d.SefStatus, &d.SefZahtev, &d.SefOkr, &xml, &sn)
	if err == sql.ErrNoRows {
		return nil, greska("Dokument nije pronađen.")
	}
	if err != nil {
		return nil, err
	}
	d.ImaXML = xml != ""
	d.Stavke = []stavka{}
	rs, err := u.Query("SELECT id,artikal_id,naziv,jm,kol,cena,rabat,kat,razlog,osnovica,fiks FROM stavke WHERE dok_id=? ORDER BY rb", id)
	if err != nil {
		return nil, err
	}
	for rs.Next() {
		var s stavka
		if err := rs.Scan(&s.ID, &s.ArtikalID, &s.Naziv, &s.JM, &s.Kol, &s.Cena, &s.Rabat, &s.Kat, &s.Razlog, &s.Osnovica, &s.Fiks); err != nil {
			rs.Close()
			return nil, err
		}
		d.Stavke = append(d.Stavke, s)
	}
	rs.Close()
	d.Zbir = saberi(d.Stavke, d.Pdv20Fix, d.Pdv10Fix)
	if sn != "" {
		d.Snimak = &snimak{}
		if err := json.Unmarshal([]byte(sn), d.Snimak); err != nil {
			return nil, err
		}
	}
	if d.RefID != nil {
		_ = u.QueryRow("SELECT broj,datum FROM dokumenti WHERE id=?", *d.RefID).Scan(&d.RefBroj, &d.RefDatum)
	}
	d.Otvoreno, err = otvoreno(u, id)
	return d, err
}

// sqlOtvoreno: koliko je ostalo da se plati po dokumentu d (ukupno - iskoriscen avans - odobrenja - uplate)
const sqlOtvoreno = `(d.ukupno-d.avans
	-COALESCE((SELECT SUM(ukupno) FROM dokumenti k WHERE k.ref_id=d.id AND k.status='proknjizen' AND k.vrsta IN('KO','UKO')),0)
	-COALESCE((SELECT SUM(iznos) FROM uplate u WHERE u.dok_id=d.id),0))`

func otvoreno(u upit, id int64) (int64, error) {
	return broj(u, `SELECT CASE WHEN d.status='proknjizen' AND d.vrsta IN('FAK','AVR','UFK') THEN `+sqlOtvoreno+` ELSE 0 END FROM dokumenti d WHERE d.id=?`, id)
}

func proveriDok(u upit, d *dokument) error {
	if vrste[d.Vrsta] == "" {
		return greska("Nepoznata vrsta dokumenta.")
	}
	if !datumOK(d.Datum) {
		return greska("Datum dokumenta nije ispravan.")
	}
	if d.Promet == "" {
		d.Promet = d.Datum
	}
	if d.Rok == "" {
		d.Rok = d.Datum
	}
	if !datumOK(d.Promet) || !datumOK(d.Rok) {
		return greska("Datum prometa ili rok plaćanja nije ispravan.")
	}
	if d.Vrsta == "KOR" {
		d.PartnerID = nil
	}
	if d.Konto != "" {
		if n, err := broj(u, "SELECT COUNT(*) FROM konta WHERE konto=?", d.Konto); err != nil || n == 0 {
			return greska("Konto %s ne postoji u kontnom planu.", d.Konto)
		}
	}
	for i := range d.Stavke {
		s := &d.Stavke[i]
		s.Naziv = strings.TrimSpace(s.Naziv)
		if s.Naziv == "" {
			return greska("Stavka %d nema naziv.", i+1)
		}
		if _, ok := kategorije[s.Kat]; !ok {
			return greska("Stavka %d nema ispravnu poresku kategoriju.", i+1)
		}
		if s.Kol == 0 || (s.Kol < 0 && d.Vrsta != "KOR") {
			return greska("Stavka %d: količina mora biti veća od nule.", i+1)
		}
		if s.Cena < 0 && !s.Fiks {
			return greska("Stavka %d: cena ne može biti negativna.", i+1)
		}
		if s.Rabat < 0 || s.Rabat > 10000 {
			return greska("Stavka %d: rabat mora biti između 0 i 100%%.", i+1)
		}
		if s.Fiks && d.Vrsta != "UFK" && d.Vrsta != "UKO" {
			s.Fiks = false
		}
		lim := puta(s.Kol, s.Cena)
		if lim.BitLen() > 80 || math.Abs(float64(s.Kol)) > 1e13 || s.Cena > 1e14 {
			return greska("Stavka %d: iznos je prevelik.", i+1)
		}
		if d.Vrsta == "KOR" && s.ArtikalID == nil {
			return greska("Korekcija zaliha: stavka %d mora biti roba iz šifarnika.", i+1)
		}
	}
	return nil
}

func sacuvajDok(tx *sql.Tx, d *dokument) error {
	if err := proveriDok(tx, d); err != nil {
		return err
	}
	z := saberi(d.Stavke, d.Pdv20Fix, d.Pdv10Fix)
	god, _ := strconv.Atoi(d.Datum[:4])
	if d.ID != 0 {
		var st string
		if err := tx.QueryRow("SELECT status FROM dokumenti WHERE id=?", d.ID).Scan(&st); err != nil {
			return greska("Dokument nije pronađen.")
		}
		if st != "nacrt" {
			return greska("Proknjižen dokument ne može da se menja. Koristi storno ili knjižno odobrenje.")
		}
		if _, err := tx.Exec(`UPDATE dokumenti SET broj=?,god=?,datum=?,promet=?,rok=?,partner_id=?,napomena=?,mesto=?,ref_id=?,konto=?,odbitak=?,vraca=?,porudzbina=?,ugovor=?,
			osnovica=?,pdv=?,ukupno=?,pdv20_fix=?,pdv10_fix=? WHERE id=?`, strings.TrimSpace(d.Broj), god, d.Datum, d.Promet, d.Rok, d.PartnerID, d.Napomena, d.Mesto, d.RefID, d.Konto, d.Odbitak, d.Vraca,
			d.Porudzbina, d.Ugovor, z.Osnovica, z.PDV, z.Ukupno, d.Pdv20Fix, d.Pdv10Fix, d.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM stavke WHERE dok_id=?", d.ID); err != nil {
			return err
		}
	} else {
		r, err := tx.Exec(`INSERT INTO dokumenti(vrsta,broj,god,datum,promet,rok,partner_id,napomena,mesto,ref_id,konto,odbitak,vraca,porudzbina,ugovor,osnovica,pdv,ukupno,pdv20_fix,pdv10_fix)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, d.Vrsta, strings.TrimSpace(d.Broj), god, d.Datum, d.Promet, d.Rok, d.PartnerID, d.Napomena, d.Mesto, d.RefID, d.Konto, d.Odbitak, d.Vraca,
			d.Porudzbina, d.Ugovor, z.Osnovica, z.PDV, z.Ukupno, d.Pdv20Fix, d.Pdv10Fix)
		if err != nil {
			return err
		}
		d.ID, _ = r.LastInsertId()
	}
	for i, s := range d.Stavke {
		if _, err := tx.Exec("INSERT INTO stavke(dok_id,rb,artikal_id,naziv,jm,kol,cena,rabat,kat,razlog,osnovica,fiks) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",
			d.ID, i+1, s.ArtikalID, s.Naziv, s.JM, s.Kol, s.Cena, s.Rabat, s.Kat, strings.TrimSpace(s.Razlog), s.Osnovica, s.Fiks); err != nil {
			return err
		}
	}
	return sacuvajAvanse(tx, d)
}

var vodeciBroj = regexp.MustCompile(`^\D*(\d{1,9})`)

func dodeliBroj(tx *sql.Tx, d *dokument) (int64, error) {
	god := d.Datum[:4]
	if d.Vrsta == "UFK" || d.Vrsta == "UKO" {
		if d.Broj == "" {
			return 0, greska("Upiši broj računa dobavljača.")
		}
		if n, err := broj(tx, "SELECT COUNT(*) FROM dokumenti WHERE vrsta=? AND broj=? AND partner_id=? AND id<>? AND status<>'storniran'", d.Vrsta, d.Broj, d.PartnerID, d.ID); err != nil || n > 0 {
			return 0, greska("Račun broj %s od ovog dobavljača je već unet.", d.Broj)
		}
		return 0, nil
	}
	if d.Broj == "" {
		n, err := broj(tx, "SELECT MAX(redni) FROM dokumenti WHERE vrsta=? AND god=? AND status<>'nacrt'", d.Vrsta, god)
		if err != nil {
			return 0, err
		}
		pref := map[string]string{"PON": "P-", "OTP": "O-", "KO": "KO-", "AVR": "A-", "KOR": "K-"}[d.Vrsta]
		for {
			n++
			d.Broj = fmt.Sprintf("%s%d/%s", pref, n, god)
			c, err := broj(tx, "SELECT COUNT(*) FROM dokumenti WHERE vrsta=? AND broj=? AND id<>?", d.Vrsta, d.Broj, d.ID)
			if err != nil {
				return 0, err
			}
			if c == 0 {
				return n, nil
			}
		}
	}
	if n, err := broj(tx, "SELECT COUNT(*) FROM dokumenti WHERE vrsta=? AND broj=? AND id<>? AND status<>'nacrt'", d.Vrsta, d.Broj, d.ID); err != nil || n > 0 {
		return 0, greska("Broj %s je već iskorišćen.", d.Broj)
	}
	var n int64
	if m := vodeciBroj.FindStringSubmatch(d.Broj); m != nil {
		n, _ = strconv.ParseInt(m[1], 10, 64)
	}
	return n, nil
}

// ---- finansijsko knjizenje ----

type stavNaloga struct {
	Konto     string `json:"konto"`
	PartnerID *int64 `json:"partner_id"`
	Dug       int64  `json:"dug"`
	Pot       int64  `json:"pot"`
}

func upisiNalog(tx *sql.Tx, datum, opis string, dokID, uplataID *int64, st []stavNaloga) (int64, error) {
	var dug, pot int64
	var ok []stavNaloga
	for _, s := range st {
		if s.Dug == 0 && s.Pot == 0 {
			continue
		}
		dug += s.Dug
		pot += s.Pot
		ok = append(ok, s)
	}
	if len(ok) == 0 {
		return 0, nil
	}
	if dug != pot {
		return 0, greska("Nalog nije u ravnoteži: duguje %s, potražuje %s.", dinara(dug), dinara(pot))
	}
	god, _ := strconv.Atoi(datum[:4])
	n, err := broj(tx, "SELECT MAX(broj) FROM nalozi WHERE god=?", god)
	if err != nil {
		return 0, err
	}
	r, err := tx.Exec("INSERT INTO nalozi(god,broj,datum,opis,dok_id,uplata_id) VALUES(?,?,?,?,?,?)", god, n+1, datum, opis, dokID, uplataID)
	if err != nil {
		return 0, err
	}
	id, _ := r.LastInsertId()
	for _, s := range ok {
		if c, _ := broj(tx, "SELECT COUNT(*) FROM konta WHERE konto=?", s.Konto); c == 0 {
			return 0, greska("Konto %s ne postoji u kontnom planu.", s.Konto)
		}
		if _, err := tx.Exec("INSERT INTO knjizenja(nalog_id,konto,partner_id,dug,pot) VALUES(?,?,?,?,?)", id, s.Konto, s.PartnerID, s.Dug, s.Pot); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func stanjeArtikla(u upit, id int64) (kol, vr int64, err error) {
	err = u.QueryRow("SELECT COALESCE(SUM(kol),0),COALESCE(SUM(vrednost),0) FROM kretanja WHERE artikal_id=?", id).Scan(&kol, &vr)
	return
}

func jeRoba(u upit, id *int64) bool {
	if id == nil {
		return false
	}
	n, _ := broj(u, "SELECT roba FROM artikli WHERE id=?", *id)
	return n == 1
}

// izlaz skida robu sa zalihe po prosecnoj nabavnoj ceni i vraca nabavnu vrednost
func izlaz(tx *sql.Tx, d *dokument, datum string, s *stavka, kol int64) (int64, error) {
	k, v, err := stanjeArtikla(tx, *s.ArtikalID)
	if err != nil {
		return 0, err
	}
	if k < kol && postavka(tx, "minus") != "1" {
		return 0, greska("Nema dovoljno na stanju: %s (stanje %s, potrebno %s). Unesi nabavku ili korekciju zaliha, ili dozvoli minus u podešavanjima.", s.Naziv, kolicina(k), kolicina(kol))
	}
	var vr int64
	switch {
	case k == kol:
		vr = v
	case k > kol:
		vr = podeli(puta(v, kol), k)
	default: // prodaja u minus: ono sto fali vrednuje se po poslednjoj nabavnoj ceni
		c, e := poslednjaNabavna(tx, *s.ArtikalID, kol-max(k, 0))
		if e != nil {
			return 0, e
		}
		if k > 0 {
			vr = v
		}
		vr += c
	}
	_, err = tx.Exec("INSERT INTO kretanja(datum,artikal_id,dok_id,kol,vrednost) VALUES(?,?,?,?,?)", datum, *s.ArtikalID, d.ID, -kol, -vr)
	return vr, err
}

// poslednjaNabavna vraca vrednost kolicine po ceni poslednje nabavke
func poslednjaNabavna(u upit, artikal, kol int64) (int64, error) {
	var k, v int64
	err := u.QueryRow("SELECT k.kol,k.vrednost FROM kretanja k JOIN dokumenti d ON d.id=k.dok_id WHERE k.artikal_id=? AND k.kol>0 AND d.vrsta IN('UFK','KOR') ORDER BY k.id DESC LIMIT 1", artikal).Scan(&k, &v)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return podeli(puta(v, kol), k), nil
}

// poravnajZalihu: kad nestane sva roba, ne sme da ostane vrednost, a preostala roba ne sme da vredi manje od nule.
// To nastaje kad se stornira stara nabavka posle prodaje. Razlika ide na nabavnu vrednost prodate robe.
func poravnajZalihu(tx *sql.Tx, dokID int64, datum string) (int64, error) {
	l, err := redovi(tx, "SELECT DISTINCT artikal_id a FROM kretanja WHERE dok_id=?", dokID)
	if err != nil {
		return 0, err
	}
	var ukupno int64
	for _, r := range l {
		a := r["a"].(int64)
		k, v, err := stanjeArtikla(tx, a)
		if err != nil {
			return 0, err
		}
		var treba int64
		switch {
		case k == 0 && v != 0:
		case k > 0 && v < 0, k < 0 && v > 0:
			if treba, err = poslednjaNabavna(tx, a, k); err != nil {
				return 0, err
			}
		default:
			continue
		}
		if _, err := tx.Exec("INSERT INTO kretanja(datum,artikal_id,dok_id,kol,vrednost) VALUES(?,?,?,0,?)", datum, a, dokID, treba-v); err != nil {
			return 0, err
		}
		ukupno += treba - v
	}
	return ukupno, nil
}

func ulaz(tx *sql.Tx, d *dokument, s *stavka, kol, vr int64) error {
	_, err := tx.Exec("INSERT INTO kretanja(datum,artikal_id,dok_id,kol,vrednost) VALUES(?,?,?,?,?)", d.Datum, *s.ArtikalID, d.ID, kol, vr)
	return err
}

func proknjizi(tx *sql.Tx, id int64) error {
	d, err := ucitajDok(tx, id)
	if err != nil {
		return err
	}
	if d.Status != "nacrt" {
		return greska("Dokument je već proknjižen.")
	}
	if len(d.Stavke) == 0 {
		return greska("Dokument nema nijednu stavku.")
	}
	if err := proveriDok(tx, d); err != nil {
		return err
	}
	f := mojaFirma(tx)
	if f.Naziv == "" || f.PIB == "" {
		return greska("Prvo popuni podatke o svojoj firmi u podešavanjima.")
	}
	sn := snimak{Firma: f}
	if d.Vrsta != "KOR" {
		if d.PartnerID == nil {
			return greska("Izaberi partnera.")
		}
		if sn.Partner, err = ucitajPartnera(tx, *d.PartnerID); err != nil {
			return err
		}
	}
	izlazni := d.Vrsta == "FAK" || d.Vrsta == "KO" || d.Vrsta == "PON" || d.Vrsta == "AVR"
	if izlazni && !f.PDV {
		for i, s := range d.Stavke {
			if s.Kat == "S20" || s.Kat == "S10" {
				return greska("Firma nije u sistemu PDV-a, a stavka %d ima stopu %s. Promeni kategoriju u SS.", i+1, s.Kat)
			}
		}
	}
	if d.Zbir.Ukupno < 0 {
		return greska("Ukupan iznos dokumenta ne može biti negativan.")
	}
	if d.Vrsta == "KO" {
		if d.RefID == nil {
			return greska("Knjižno odobrenje mora da se veže za proknjiženu fakturu.")
		}
		r, err := ucitajDok(tx, *d.RefID)
		if err != nil {
			return err
		}
		if r.Vrsta != "FAK" || r.Status != "proknjizen" || r.PartnerID == nil || *r.PartnerID != *d.PartnerID {
			return greska("Knjižno odobrenje mora da se veže za proknjiženu fakturu istog kupca.")
		}
		dato, err := broj(tx, "SELECT COALESCE(SUM(ukupno),0) FROM dokumenti WHERE ref_id=? AND vrsta='KO' AND status='proknjizen'", r.ID)
		if err != nil {
			return err
		}
		if dato+d.Zbir.Ukupno > r.Zbir.Ukupno {
			return greska("Odobrenje je veće od preostalog iznosa fakture (%s).", dinara(r.Zbir.Ukupno-dato))
		}
	}
	redni, err := dodeliBroj(tx, d)
	if err != nil {
		return err
	}

	p := d.PartnerID
	var nal []stavNaloga
	dodaj := func(k string, part *int64, dug, pot int64) { nal = append(nal, stavNaloga{k, part, dug, pot}) }
	var roba, ostalo, nabavna, iskorisceno int64
	zn := int64(1)
	if d.Vrsta == "KO" || d.Vrsta == "UKO" {
		zn = -1 // crveni storno: iste strane, negativan iznos
	}
	switch d.Vrsta {
	case "FAK", "KO":
		for i := range d.Stavke {
			s := &d.Stavke[i]
			if !jeRoba(tx, s.ArtikalID) {
				ostalo += s.Osnovica
				continue
			}
			roba += s.Osnovica
			if d.Vrsta == "FAK" {
				v, err := izlaz(tx, d, d.Datum, s, s.Kol)
				if err != nil {
					return err
				}
				nabavna += v
			} else if d.Vraca {
				// roba se vraca po nabavnoj vrednosti po kojoj je izasla
				var ik, iv, vk, vv int64
				if err := tx.QueryRow("SELECT COALESCE(-SUM(kol),0),COALESCE(-SUM(vrednost),0) FROM kretanja WHERE dok_id=? AND artikal_id=?", *d.RefID, *s.ArtikalID).Scan(&ik, &iv); err != nil {
					return err
				}
				if err := tx.QueryRow("SELECT COALESCE(SUM(k.kol),0),COALESCE(SUM(k.vrednost),0) FROM kretanja k JOIN dokumenti x ON x.id=k.dok_id WHERE x.ref_id=? AND x.vrsta='KO' AND k.artikal_id=?", *d.RefID, *s.ArtikalID).Scan(&vk, &vv); err != nil {
					return err
				}
				if s.Kol > ik-vk {
					return greska("Povrat veći od isporučenog: %s (može najviše %s).", s.Naziv, kolicina(ik-vk))
				}
				v := iv - vv
				if s.Kol != ik-vk {
					v = podeli(puta(iv, s.Kol), ik)
				}
				if err := ulaz(tx, d, s, s.Kol, v); err != nil {
					return err
				}
				nabavna += v
			}
		}
		dodaj("2040", p, zn*d.Zbir.Ukupno, 0)
		dodaj("6040", nil, 0, zn*roba)
		dodaj("6140", nil, 0, zn*ostalo)
		for _, g := range d.Zbir.Grupe {
			if g.Kat == "S20" {
				dodaj("4700", nil, 0, zn*g.PDV)
			} else if g.Kat == "S10" {
				dodaj("4710", nil, 0, zn*g.PDV)
			}
		}
		dodaj("5010", nil, zn*nabavna, 0)
		dodaj("1320", nil, 0, zn*nabavna)
		if d.Vrsta == "FAK" {
			if iskorisceno, err = knjiziAvanse(tx, d, dodaj); err != nil {
				return err
			}
		}
	case "AVR":
		for _, g := range d.Zbir.Grupe {
			if g.PDV != 0 {
				k := "4720"
				if g.Kat == "S10" {
					k = "4730"
				}
				dodaj("4300", nil, g.PDV, 0)
				dodaj(k, nil, 0, g.PDV)
			}
		}
	case "UFK", "UKO":
		odb := d.Odbitak && f.PDV
		pdvPoGrupi := map[string]int64{}
		for _, g := range d.Zbir.Grupe {
			pdvPoGrupi[g.Kat] += g.PDV
		}
		osnPoGrupi := map[string]int64{}
		for _, s := range d.Stavke {
			osnPoGrupi[s.Kat] += s.Osnovica
		}
		for i := range d.Stavke {
			s := &d.Stavke[i]
			v := s.Osnovica
			if !odb && osnPoGrupi[s.Kat] != 0 {
				// neodbitni PDV ulazi u vrednost; ostatak od zaokruzivanja nosi poslednja stavka grupe
				x := podeli(puta(pdvPoGrupi[s.Kat], s.Osnovica), abs(osnPoGrupi[s.Kat]))
				if osnPoGrupi[s.Kat] < 0 {
					x = -x
				}
				osnPoGrupi[s.Kat] -= s.Osnovica
				pdvPoGrupi[s.Kat] -= x
				v += x
			}
			if d.Vrsta == "UFK" && jeRoba(tx, s.ArtikalID) {
				if err := ulaz(tx, d, s, s.Kol, v); err != nil {
					return err
				}
				roba += v
			} else {
				ostalo += v
			}
		}
		k := d.Konto
		if k == "" {
			k = "5390"
		}
		dodaj("1320", nil, zn*roba, 0)
		dodaj(k, nil, zn*ostalo, 0)
		for _, g := range d.Zbir.Grupe {
			switch {
			case g.Kat == "S20" && odb:
				dodaj("2700", nil, zn*g.PDV, 0)
			case g.Kat == "S10" && odb:
				dodaj("2710", nil, zn*g.PDV, 0)
			case (g.Kat == "AE20" || g.Kat == "AE10") && f.PDV:
				// obrnuto obracunavanje: kupac sam obracunava PDV
				st, ul, iz := int64(20), "2700", "4700"
				if g.Kat == "AE10" {
					st, ul, iz = 10, "2710", "4710"
				}
				x := podeli(puta(g.Osnovica, st), 100)
				if !odb {
					ul = k
				}
				dodaj(ul, nil, zn*x, 0)
				dodaj(iz, nil, 0, zn*x)
			}
		}
		dodaj("4350", p, 0, zn*d.Zbir.Ukupno)
	case "KOR":
		for i := range d.Stavke {
			s := &d.Stavke[i]
			if !jeRoba(tx, s.ArtikalID) {
				return greska("%s nije roba koja se prati na zalihi.", s.Naziv)
			}
			if s.Kol > 0 {
				if err := ulaz(tx, d, s, s.Kol, s.Osnovica); err != nil {
					return err
				}
				k := d.Konto
				if k == "" {
					k = "6740"
				}
				dodaj("1320", nil, s.Osnovica, 0)
				dodaj(k, nil, 0, s.Osnovica)
			} else {
				v, err := izlaz(tx, d, d.Datum, s, -s.Kol)
				if err != nil {
					return err
				}
				k := d.Konto
				if k == "" {
					k = "5740"
				}
				dodaj(k, nil, v, 0)
				dodaj("1320", nil, 0, v)
			}
		}
	}
	raz, err := poravnajZalihu(tx, d.ID, d.Datum)
	if err != nil {
		return err
	}
	dodaj("1320", nil, raz, 0)
	dodaj("5010", nil, 0, raz)
	if _, err := upisiNalog(tx, d.Datum, vrste[d.Vrsta]+" "+d.Broj, &d.ID, nil, nal); err != nil {
		return err
	}
	poziv := ""
	if izlazni {
		// cifra posle godine je vrsta dokumenta, da faktura 1 i predracun 1 nemaju isti poziv na broj
		poziv = pozivNaBroj(d.Datum[:4] + map[string]string{"FAK": "1", "PON": "2", "AVR": "3", "KO": "4"}[d.Vrsta] + cifre(strings.TrimSuffix(d.Broj, "/"+d.Datum[:4])))
	}
	js, _ := json.Marshal(sn)
	_, err = tx.Exec("UPDATE dokumenti SET status='proknjizen',broj=?,redni=?,snimak=?,poziv=?,osnovica=?,pdv=?,ukupno=?,avans=? WHERE id=?", d.Broj, redni, string(js), poziv, d.Zbir.Osnovica, d.Zbir.PDV, d.Zbir.Ukupno, iskorisceno, d.ID)
	if err != nil || d.Vrsta != "AVR" {
		return err
	}
	// novac je obicno vec stigao: vezi neraspoređenu uplatu avansa istog kupca i istog iznosa
	_, err = tx.Exec("UPDATE uplate SET dok_id=? WHERE id=(SELECT id FROM uplate WHERE partner_id=? AND konto='4300' AND dok_id IS NULL AND smer='U' AND iznos=? ORDER BY datum,id LIMIT 1)", d.ID, *d.PartnerID, d.Zbir.Ukupno)
	return err
}

func stornoMoguc(u upit, d *dokument, datum string) error {
	if d.Status != "proknjizen" {
		return greska("Samo proknjižen dokument može da se stornira.")
	}
	if !datumOK(datum) || datum < d.Datum {
		return greska("Datum storna ne može biti pre datuma dokumenta.")
	}
	if n, err := broj(u, "SELECT COUNT(*) FROM uplate WHERE dok_id=?", d.ID); err != nil || n > 0 {
		return greska("Po ovom dokumentu postoje uplate. Prvo ih obriši.")
	}
	if n, err := broj(u, "SELECT COUNT(*) FROM dokumenti WHERE ref_id=? AND status='proknjizen' AND vrsta IN('KO','UKO')", d.ID); err != nil || n > 0 {
		return greska("Za ovu fakturu postoji knjižno odobrenje. Prvo storniraj njega.")
	}
	if n, err := broj(u, "SELECT COUNT(*) FROM avansi a JOIN dokumenti f ON f.id=a.faktura_id WHERE a.avans_id=? AND f.status='proknjizen'", d.ID); err != nil || n > 0 {
		return greska("Avans je iskorišćen na konačnoj fakturi. Prvo storniraj nju.")
	}
	return nil
}

func storniraj(tx *sql.Tx, id int64, datum string) error {
	d, err := ucitajDok(tx, id)
	if err != nil {
		return err
	}
	if err := stornoMoguc(tx, d, datum); err != nil {
		return err
	}
	kr, err := redovi(tx, "SELECT artikal_id,SUM(kol) kol,SUM(vrednost) vr FROM kretanja WHERE dok_id=? GROUP BY artikal_id", id)
	if err != nil {
		return err
	}
	for _, k := range kr {
		kol := k["kol"].(int64)
		if kol > 0 && postavka(tx, "minus") != "1" {
			st, _, err := stanjeArtikla(tx, k["artikal_id"].(int64))
			if err != nil {
				return err
			}
			if st < kol {
				return greska("Storno nije moguć: roba sa ovog dokumenta je već izašla sa zalihe.")
			}
		}
		if _, err := tx.Exec("INSERT INTO kretanja(datum,artikal_id,dok_id,kol,vrednost) VALUES(?,?,?,?,?)", datum, k["artikal_id"], id, -kol, -k["vr"].(int64)); err != nil {
			return err
		}
	}
	kn, err := redovi(tx, "SELECT k.konto,k.partner_id,k.dug,k.pot FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE n.dok_id=?", id)
	if err != nil {
		return err
	}
	var nal []stavNaloga
	for _, k := range kn {
		s := stavNaloga{Konto: k["konto"].(string), Dug: -k["dug"].(int64), Pot: -k["pot"].(int64)}
		if x, ok := k["partner_id"].(int64); ok {
			s.PartnerID = &x
		}
		nal = append(nal, s)
	}
	raz, err := poravnajZalihu(tx, id, datum)
	if err != nil {
		return err
	}
	nal = append(nal, stavNaloga{Konto: "1320", Dug: raz}, stavNaloga{Konto: "5010", Pot: raz})
	if _, err := upisiNalog(tx, datum, "STORNO "+vrste[d.Vrsta]+" "+d.Broj, &id, nil, nal); err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE dokumenti SET status='storniran',storno_datum=? WHERE id=?", datum, id)
	return err
}

// kopiraj pravi nacrt druge vrste od postojeceg dokumenta (predracun -> faktura, faktura -> otpremnica...)
func kopiraj(tx *sql.Tx, id int64, vrsta string) (int64, error) {
	d, err := ucitajDok(tx, id)
	if err != nil {
		return 0, err
	}
	if (vrsta == "KO" && (d.Vrsta != "FAK" || d.Status != "proknjizen")) || d.Vrsta == "KOR" || d.Vrsta[0] == 'U' || vrsta == "" || vrsta[0] == 'U' || vrsta == "KOR" {
		return 0, greska("Ovaj prenos nije moguć.")
	}
	dan := sada().Format("2006-01-02")
	dana := int64(15)
	if d.PartnerID != nil {
		dana, _ = broj(tx, "SELECT rok FROM partneri WHERE id=?", *d.PartnerID)
	}
	n := &dokument{Vrsta: vrsta, Datum: dan, Promet: dan, Rok: sada().AddDate(0, 0, int(dana)).Format("2006-01-02"), PartnerID: d.PartnerID, Mesto: d.Mesto, Odbitak: true, Vraca: true,
		Porudzbina: d.Porudzbina, Ugovor: d.Ugovor, Stavke: d.Stavke}
	if vrsta != d.Vrsta {
		n.RefID = &d.ID
	}
	if vrsta == "AVR" {
		// predracun je po stavkama, a avans se iskazuje jednim iznosom po poreskoj stopi
		if d.Vrsta != "PON" {
			return 0, greska("Avansni račun se pravi iz predračuna ili prazan.")
		}
		n.Rok, n.Stavke = dan, nil
		for _, g := range d.Zbir.Grupe {
			n.Stavke = append(n.Stavke, stavka{Naziv: "Avans po predračunu " + d.Broj, JM: "kom", Kol: 1000, Cena: g.Osnovica * 100, Kat: g.Kat, Razlog: g.Razlog})
		}
	}
	if vrsta == "FAK" && d.Vrsta == "PON" && d.PartnerID != nil {
		// ponudi avanse placene po ovom predracunu
		sl, err := slobodniAvansi(tx, *d.PartnerID, 0)
		if err != nil {
			return 0, err
		}
		for _, a := range sl {
			if x, _ := broj(tx, "SELECT ref_id FROM dokumenti WHERE id=?", a.ID); x == d.ID {
				a.Iznos = a.Ostalo
				n.Avansi = append(n.Avansi, a)
			}
		}
	}
	err = sacuvajDok(tx, n)
	return n.ID, err
}

// ---- uplate ----

type uplata struct {
	ID        int64  `json:"id"`
	Datum     string `json:"datum"`
	Smer      string `json:"smer"`  // U = naplata (ulaz novca), I = isplata
	Nacin     string `json:"nacin"` // banka | gotovina
	PartnerID *int64 `json:"partner_id"`
	DokID     *int64 `json:"dok_id"`
	Iznos     int64  `json:"iznos"`
	Konto     string `json:"konto"`
	Opis      string `json:"opis"`
	Izvod     string `json:"izvod"` // kljuc stavke izvoda, protiv dvostrukog uvoza
}

func upisiUplatu(tx *sql.Tx, u *uplata) error {
	if !datumOK(u.Datum) {
		return greska("Datum nije ispravan.")
	}
	if u.Iznos <= 0 {
		return greska("Iznos mora biti veći od nule.")
	}
	if (u.Smer != "U" && u.Smer != "I") || (u.Nacin != "banka" && u.Nacin != "gotovina") {
		return greska("Neispravna vrsta plaćanja.")
	}
	opis := u.Opis
	if u.DokID != nil {
		d, err := ucitajDok(tx, *u.DokID)
		if err != nil {
			return err
		}
		if (d.Vrsta == "UFK") == (u.Smer == "U") || (d.Vrsta != "FAK" && d.Vrsta != "AVR" && d.Vrsta != "UFK") || d.Status != "proknjizen" {
			return greska("Uplata ne odgovara izabranom dokumentu.")
		}
		if u.Iznos > d.Otvoreno {
			return greska("Iznos je veći od preostalog duga (%s). Višak unesi kao posebnu uplatu bez dokumenta.", dinara(d.Otvoreno))
		}
		u.PartnerID = d.PartnerID
		u.Konto = ""
		if d.Vrsta == "AVR" {
			u.Konto = "4300"
		}
		if opis == "" {
			opis = vrste[d.Vrsta] + " " + d.Broj
		}
	}
	protiv := u.Konto
	if protiv == "" {
		if u.PartnerID == nil {
			return greska("Izaberi partnera ili konto.")
		}
		protiv = "2040"
		if u.Smer == "I" {
			protiv = "4350"
		}
	}
	nov := "2410"
	if u.Nacin == "gotovina" {
		nov = "2430"
	}
	if protiv == nov {
		return greska("Konto protivstavke ne može biti isti kao konto novca.")
	}
	r, err := tx.Exec("INSERT INTO uplate(datum,smer,nacin,partner_id,dok_id,iznos,konto,opis,izvod) VALUES(?,?,?,?,?,?,?,?,?)", u.Datum, u.Smer, u.Nacin, u.PartnerID, u.DokID, u.Iznos, u.Konto, opis, u.Izvod)
	if err != nil {
		return err
	}
	u.ID, _ = r.LastInsertId()
	a, b := stavNaloga{Konto: nov, Dug: u.Iznos}, stavNaloga{Konto: protiv, PartnerID: u.PartnerID, Pot: u.Iznos}
	ime := "Naplata: "
	if u.Smer == "I" {
		a, b = stavNaloga{Konto: protiv, PartnerID: u.PartnerID, Dug: u.Iznos}, stavNaloga{Konto: nov, Pot: u.Iznos}
		ime = "Isplata: "
	}
	_, err = upisiNalog(tx, u.Datum, ime+opis, nil, &u.ID, []stavNaloga{a, b})
	return err
}

func obrisiUplatu(tx *sql.Tx, id int64) error {
	if n, err := broj(tx, "SELECT COUNT(*) FROM uplate u JOIN avansi a ON a.avans_id=u.dok_id JOIN dokumenti f ON f.id=a.faktura_id AND f.status='proknjizen' WHERE u.id=?", id); err != nil || n > 0 {
		return greska("Ovaj avans je već iskorišćen na konačnoj fakturi. Prvo storniraj nju.")
	}
	if _, err := tx.Exec("DELETE FROM nalozi WHERE uplata_id=?", id); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM uplate WHERE id=?", id)
	return err
}

// ---- ispis brojeva ----

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// dinara: 123456 -> "1.234,56"
func dinara(p int64) string {
	s := strconv.FormatInt(abs(p)/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	s += fmt.Sprintf(",%02d", abs(p)%100)
	if p < 0 {
		s = "-" + s
	}
	return s
}

// decimalno: ceo broj sa n decimala, tacka kao separator (za XML)
func decimalno(x int64, n int) string {
	m := int64(math.Pow10(n))
	s := fmt.Sprintf("%d.%0*d", abs(x)/m, n, abs(x)%m)
	if x < 0 {
		s = "-" + s
	}
	return s
}
func kolicina(k int64) string {
	return strings.Replace(strings.TrimRight(strings.TrimRight(decimalno(k, 3), "0"), "."), ".", ",", 1)
}
