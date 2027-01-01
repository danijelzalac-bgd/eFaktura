package main

// izvod.go - uvoz bankovnog izvoda i predlog zatvaranja faktura.
// Formati: Asseco Office Banking / FX Client XML, Raiffeisen (ROL) XML, Halcom TXT i Halcom prosireni TXT.

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

type promet struct {
	Datum   string   `json:"datum"`
	Smer    string   `json:"smer"`
	Iznos   int64    `json:"iznos"`
	Naziv   string   `json:"naziv"`
	Racun   string   `json:"racun"`
	Svrha   string   `json:"svrha"`
	Pozivi  []string `json:"pozivi"`
	Kljuc   string   `json:"kljuc"`
	Vec     bool     `json:"vec"`
	DokID   *int64   `json:"dok_id"`
	Partner *int64   `json:"partner_id"`
	Konto   string   `json:"konto"`
	Razlog  string   `json:"razlog"`
}

type izvod struct {
	Racun  string   `json:"racun"`
	Broj   string   `json:"broj"`
	Format string   `json:"format"`
	Stavke []promet `json:"stavke"`
}

func uUTF8(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if utf8.Valid(b) {
		return string(b)
	}
	x, err := charmap.Windows1250.NewDecoder().Bytes(b)
	if err != nil {
		return string(b)
	}
	return string(x)
}

func danIz(s string, oblici ...string) (string, error) {
	s = strings.TrimSpace(s)
	for _, o := range oblici {
		if t, err := time.Parse(o, s); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", greska("Datum „%s“ u izvodu nije prepoznat.", s)
}

func samoRSD(v string) error {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "", "RSD", "DIN", "CSD", "941":
		return nil
	}
	return greska("Izvod je u valuti %s. Podržan je samo dinarski.", v)
}

func cist(s string) string { return strings.Join(strings.Fields(s), " ") }

// dodaj upisuje stavku; negativan iznos (storno) okrece smer
func (z *izvod) dodaj(p promet, plus bool) {
	if p.Iznos == 0 {
		return
	}
	if p.Iznos < 0 {
		p.Iznos, plus = -p.Iznos, !plus
	}
	p.Smer = "I"
	if plus {
		p.Smer = "U"
	}
	p.Naziv, p.Svrha = cist(p.Naziv), cist(p.Svrha)
	var q []string
	for _, x := range p.Pozivi {
		if x = strings.TrimSpace(x); cifre(x) != "" && strings.Trim(cifre(x), "0") != "" {
			q = append(q, x)
		}
	}
	p.Pozivi = q
	z.Stavke = append(z.Stavke, p)
}

type xAsseco struct {
	Valuta string `xml:"curdef"`
	Racun  string `xml:"acctid"`
	Broj   string `xml:"stmtnumber"`
	St     []struct {
		ID     string `xml:"fitid"`
		Smer   string `xml:"benefit"`
		Naziv  string `xml:"payeeinfo>name"`
		Racun  string `xml:"payeeaccountinfo>acctid"`
		Datum  string `xml:"dtposted"`
		Iznos  string `xml:"trnamt"`
		Svrha  string `xml:"purpose"`
		Poziv1 string `xml:"refnumber"`
		Poziv2 string `xml:"payeerefnumber"`
	} `xml:"trnlist>stmttrn"`
}
type xROL struct {
	Z struct {
		Broj  string `xml:"BrojIzvoda,attr"`
		Datum string `xml:"DatumIzvoda,attr"`
		Racun string `xml:"Partija,attr"`
	} `xml:"Zaglavlje"`
	St []struct {
		Naziv  string `xml:"NalogKorisnik,attr"`
		Racun  string `xml:"BrojRacunaPrimaocaPosiljaoca,attr"`
		Svrha  string `xml:"Opis,attr"`
		Dug    string `xml:"Duguje,attr"`
		Pot    string `xml:"Potrazuje,attr"`
		Poziv1 string `xml:"PozivNaBrojZaduzenjaOdobrenja,attr"`
		Poziv2 string `xml:"PozivNaBrojKorisnika,attr"`
		Ref    string `xml:"Referenca,attr"`
	} `xml:"Stavke"`
}

func citajIzvodXML(s string) ([]izvod, error) {
	d := xml.NewDecoder(strings.NewReader(s))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // tekst je vec UTF-8
	var out []izvod
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, greska("XML izvoda nije ispravan: %v", err)
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch strings.ToLower(e.Name.Local) {
		case "stmtrs", "pmtnotification":
			var x xAsseco
			if err := d.DecodeElement(&x, &e); err != nil {
				return nil, greska("XML izvoda nije ispravan: %v", err)
			}
			if err := samoRSD(x.Valuta); err != nil {
				return nil, err
			}
			z := izvod{Racun: x.Racun, Broj: x.Broj, Format: "Office Banking"}
			for _, s := range x.St {
				dan := strings.TrimSpace(s.Datum)
				if len(dan) > 10 {
					dan = dan[:10]
				}
				dan, err := danIz(dan, "2006-01-02", "02.01.2006")
				if err != nil {
					return nil, err
				}
				iz, ok := citaj(strings.Replace(s.Iznos, ",", ".", 1), 2)
				if !ok {
					return nil, greska("Iznos „%s“ u izvodu nije ispravan.", s.Iznos)
				}
				sm := strings.ToLower(strings.TrimSpace(s.Smer))
				if sm != "credit" && sm != "debit" {
					return nil, greska("Nepoznat smer „%s“ u izvodu.", s.Smer)
				}
				z.dodaj(promet{Datum: dan, Iznos: iz, Naziv: s.Naziv, Racun: s.Racun, Svrha: s.Svrha, Pozivi: []string{s.Poziv1, s.Poziv2}, Kljuc: s.ID}, sm == "credit")
			}
			out = append(out, z)
		case "transakcioniracunprivredaizvod":
			var x xROL
			if err := d.DecodeElement(&x, &e); err != nil {
				return nil, greska("XML izvoda nije ispravan: %v", err)
			}
			dan, err := danIz(x.Z.Datum, "02.01.2006", "2.1.2006", "2006-01-02")
			if err != nil {
				return nil, err
			}
			z := izvod{Racun: x.Z.Racun, Broj: x.Z.Broj, Format: "Raiffeisen XML"}
			for _, s := range x.St {
				a, ok1 := citaj(strings.Replace(s.Dug, ",", ".", 1), 2)
				b, ok2 := citaj(strings.Replace(s.Pot, ",", ".", 1), 2)
				if !ok1 || !ok2 {
					return nil, greska("Iznos u izvodu nije ispravan.")
				}
				z.dodaj(promet{Datum: dan, Iznos: b - a, Naziv: s.Naziv, Racun: s.Racun, Svrha: s.Svrha, Pozivi: []string{s.Poziv1, s.Poziv2}, Kljuc: s.Ref}, true)
			}
			out = append(out, z)
		case "racunprivredaizvod":
			return nil, greska("Devizni izvod nije podržan.")
		}
	}
	return out, nil
}

// Halcom: fiksna sirina, 280 znakova po redu
func citajHalcom(redovi []string) (izvod, error) {
	z := izvod{Format: "Halcom"}
	for _, l := range redovi {
		r := []rune(l)
		p := func(od, n int) string { return strings.TrimSpace(string(r[od-1 : od-1+n])) }
		dan, err := danIz(p(21, 8), "02.01.06")
		if err != nil {
			return z, err
		}
		iz, ok := citaj(strings.TrimLeft(p(91, 15), "0")+"", 0)
		if !ok {
			return z, greska("Iznos u izvodu nije ispravan.")
		}
		oz := p(19, 2)
		z.Racun = p(73, 18)
		// 10 na teret, 20 u korist, 30 storno na teret (novac se vraca), 40 storno u korist
		z.dodaj(promet{Datum: dan, Iznos: iz, Racun: p(1, 18), Svrha: p(160, 36), Naziv: p(206, 35), Pozivi: []string{p(138, 22), p(114, 22)}, Kljuc: p(241, 22)}, oz == "20" || oz == "30")
	}
	return z, nil
}

func citajHalcomProsireni(redovi []string) (izvod, error) {
	z := izvod{Format: "Halcom prošireni"}
	kol := map[string]int{}
	for i, k := range strings.Split(strings.ToUpper(redovi[0]), "#") {
		kol[strings.TrimSpace(k)] = i
	}
	for _, k := range []string{"DATUM_KNJ", "ZNESEK_V_BREME", "ZNESEK_V_DOBRO"} {
		if _, ok := kol[k]; !ok {
			return z, greska("U izvodu nedostaje kolona %s.", k)
		}
	}
	for _, l := range redovi[1:] {
		f := strings.Split(l, "#")
		p := func(k string) string {
			if i, ok := kol[k]; ok && i < len(f) {
				return strings.TrimSpace(f[i])
			}
			return ""
		}
		if err := samoRSD(p("VALUTA")); err != nil {
			return z, err
		}
		dan, err := danIz(p("DATUM_KNJ"), "02.01.2006", "2.1.2006")
		if err != nil {
			return z, err
		}
		n := func(s string) (int64, bool) {
			return citaj(strings.Replace(strings.ReplaceAll(s, ".", ""), ",", ".", 1), 2)
		}
		a, ok1 := n(p("ZNESEK_V_BREME"))
		b, ok2 := n(p("ZNESEK_V_DOBRO"))
		if !ok1 || !ok2 {
			return z, greska("Iznos u izvodu nije ispravan.")
		}
		z.Racun, z.Broj = p("ST_RACUNA"), p("ST_IZPISKA")
		z.dodaj(promet{Datum: dan, Iznos: b - a, Racun: p("RAC_NAL_PREJ"), Svrha: p("NAMEN"), Naziv: p("NAZIV_NAL_PREJ"), Pozivi: []string{p("SKLIC_ODOBR"), p("SKLIC_OBREM")}, Kljuc: p("ID_NALOGA")}, true)
	}
	return z, nil
}

func procitajIzvod(b []byte) ([]izvod, error) {
	s := uUTF8(b)
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, "<CLIENTPROFILE>") {
		return nil, greska("Devizni Halcom izvod nije podržan.")
	}
	var out []izvod
	if strings.HasPrefix(t, "<") {
		var err error
		if out, err = citajIzvodXML(t); err != nil {
			return nil, err
		}
	} else {
		var l []string
		for _, x := range strings.Split(strings.NewReplacer("\x1a", "", "\r", "").Replace(s), "\n") {
			if strings.TrimSpace(x) != "" {
				l = append(l, x)
			}
		}
		if len(l) > 1 && strings.HasPrefix(strings.ToUpper(l[0]), "ST_RACUNA#") {
			z, err := citajHalcomProsireni(l)
			if err != nil {
				return nil, err
			}
			out = []izvod{z}
		} else if len(l) > 0 {
			for _, x := range l {
				if n := utf8.RuneCountInString(x); n != 280 || !strings.Contains("10 20 30 40", string([]rune(x)[18:20])) {
					l = nil
					break
				}
			}
			if l != nil {
				z, err := citajHalcom(l)
				if err != nil {
					return nil, err
				}
				out = []izvod{z}
			}
		}
	}
	if len(out) == 0 {
		return nil, greska("Format izvoda nije prepoznat. Podržani su Office Banking XML, Raiffeisen XML i Halcom TXT. Iz elektronske banke izvezi izvod u XML ili TXT, ne PDF.")
	}
	return out, nil
}

var slovaIBrojevi = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func sazmi(s string) string {
	s = strings.ToUpper(s)
	s = strings.NewReplacer("Š", "S", "Đ", "DJ", "Č", "C", "Ć", "C", "Ž", "Z").Replace(s)
	s = slovaIBrojevi.ReplaceAllString(s, " ")
	var o []string
	for _, r := range strings.Fields(s) {
		switch r {
		case "DOO", "AD", "D", "O", "PR", "SZR", "STR", "SR", "JP", "BEOGRAD":
			continue
		}
		o = append(o, r)
	}
	return strings.Join(o, " ")
}

// istoIme: banke cesto skrate naziv ili dodaju adresu, pa je dovoljno da jedan pocinje drugim
func istoIme(a, b string) bool {
	return len(a) >= 5 && len(b) >= 5 && (a == b || strings.HasPrefix(a, b+" ") || strings.HasPrefix(b, a+" "))
}

type otvDok struct {
	id, partner, otv               int64
	vrsta, broj, poziv, ime, racun string
}

func otvoreniDok(u upit) ([]otvDok, error) {
	rs, err := redovi(u, `SELECT * FROM(SELECT d.id,d.vrsta,d.broj,d.poziv,d.partner_id,p.naziv,p.racun,CASE d.vrsta WHEN 'PON' THEN d.ukupno ELSE `+sqlOtvoreno+` END otv
		FROM dokumenti d JOIN partneri p ON p.id=d.partner_id WHERE d.status='proknjizen' AND d.vrsta IN('FAK','AVR','UFK','PON')) WHERE otv>0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var o []otvDok
	for _, r := range rs {
		o = append(o, otvDok{r["id"].(int64), r["partner_id"].(int64), r["otv"].(int64), r["vrsta"].(string), r["broj"].(string), r["poziv"].(string), sazmi(r["naziv"].(string)), racun18(r["racun"].(string))})
	}
	return o, nil
}

// predlozi trazi kome pripada svaka stavka izvoda. Nista ne upisuje.
func predlozi(u upit, z *izvod) error {
	dok, err := otvoreniDok(u)
	if err != nil {
		return err
	}
	pa, err := redovi(u, "SELECT id,naziv,racun FROM partneri WHERE aktivan=1")
	if err != nil {
		return err
	}
	puta := map[string]int{}
	for i := range z.Stavke {
		p := &z.Stavke[i]
		// kljuc protiv dvostrukog uvoza; isti redovi u istom izvodu dobijaju redni broj
		h := sha256.Sum256([]byte(strings.Join([]string{cifre(z.Racun), p.Datum, p.Smer, fmt.Sprint(p.Iznos), p.Kljuc, cifre(p.Racun), p.Naziv, p.Svrha, strings.Join(p.Pozivi, "/")}, "|")))
		k := hex.EncodeToString(h[:12])
		puta[k]++
		p.Kljuc = fmt.Sprintf("%s-%d", k, puta[k])
		if n, err := broj(u, "SELECT COUNT(*) FROM uplate WHERE izvod=?", p.Kljuc); err != nil {
			return err
		} else if n > 0 {
			p.Vec = true
			continue
		}
		ulaz := p.Smer == "U"
		rac, ime := racun18(p.Racun), sazmi(p.Naziv)
		svrha := " " + p.Svrha + " "
		ponudi := func(d *otvDok, razlog string) {
			id, pid := d.id, d.partner
			p.Partner, p.Razlog = &pid, razlog
			if d.vrsta == "PON" {
				p.Konto = "4300"
				p.Razlog = razlog + ": avans po predračunu " + d.broj
				d.otv = 0
				return
			}
			p.DokID = &id
			p.Razlog = razlog + ": " + d.broj
			d.otv -= p.Iznos
		}
		moze := func(d *otvDok) bool {
			return d.otv > 0 && (d.vrsta == "UFK") != ulaz && (p.Iznos <= d.otv || d.vrsta == "PON")
		}
		nadjen := false
		for j := range dok { // 1. poziv na broj
			d := &dok[j]
			if !moze(d) {
				continue
			}
			for _, x := range p.Pozivi {
				c := cifre(x)
				if ulaz && d.poziv != "" && (c == d.poziv || c == "97"+d.poziv) || !ulaz && len(cifre(d.broj)) >= 3 && strings.TrimLeft(c, "0") == strings.TrimLeft(cifre(d.broj), "0") {
					ponudi(d, "Poziv na broj")
					nadjen = true
					break
				}
			}
			if nadjen {
				break
			}
		}
		if nadjen {
			continue
		}
		isti := func(d *otvDok) bool {
			return (rac != "" && rac == d.racun) || istoIme(ime, d.ime)
		}
		var kand []*otvDok
		for j := range dok { // 2. isti partner i broj fakture u svrsi, 3. isti partner i tacan iznos
			d := &dok[j]
			if !moze(d) || !isti(d) {
				continue
			}
			if regexp.MustCompile(`[^0-9]` + regexp.QuoteMeta(d.broj) + `[^0-9]`).MatchString(svrha) {
				ponudi(d, "Broj u svrsi")
				nadjen = true
				break
			}
			if d.otv == p.Iznos {
				kand = append(kand, d)
			}
		}
		if nadjen {
			continue
		}
		if len(kand) == 1 {
			ponudi(kand[0], "Partner i iznos")
			continue
		}
		sv := strings.ToUpper(p.Svrha + " " + p.Naziv)
		if !ulaz && (strings.Contains(sv, "PROVIZIJ") || strings.Contains(sv, "NAKNADA ZA") || strings.Contains(sv, "ODRZAVANJE RACUNA") || strings.Contains(sv, "ODRŽAVANJE RAČUNA")) {
			p.Konto, p.Razlog = "5530", "Troškovi banke"
			continue
		}
		for _, x := range pa { // 4. samo partner
			if r := racun18(x["racun"].(string)); (rac != "" && r == rac) || istoIme(ime, sazmi(x["naziv"].(string))) {
				id := x["id"].(int64)
				p.Partner, p.Razlog = &id, "Partner, bez fakture"
				if len(kand) > 1 {
					p.Razlog = "Partner, više faktura sa istim iznosom"
				}
				break
			}
		}
	}
	return nil
}

func knjiziIzvod(tx *sql.Tx, st []uplata) (int, error) {
	n := 0
	for i := range st {
		u := &st[i]
		if u.Izvod != "" {
			if k, err := broj(tx, "SELECT COUNT(*) FROM uplate WHERE izvod=?", u.Izvod); err != nil {
				return 0, err
			} else if k > 0 {
				return 0, greska("Stavka %d je već uvezena.", i+1)
			}
		}
		u.Nacin = "banka"
		if err := upisiUplatu(tx, u); err != nil {
			return 0, greska("%s, %s: %v", lepDatum(u.Datum), dinara(u.Iznos), err)
		}
		n++
	}
	return n, nil
}
