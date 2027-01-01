package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"fmt"
	"math/big"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAvansi(t *testing.T) {
	pripremi(t)
	nabavka(t, "A", 10000, 6000000)
	// predracun 2 x 1000 + 20% = 2400
	pon := nov(t, &dokument{Vrsta: "PON", Datum: "2027-01-06", PartnerID: pi(1), Stavke: []stavka{{ArtikalID: pi(1), Naziv: "Cement", JM: "kom", Kol: 2000, Cena: 10000000, Kat: "S20"}}})
	pd, _ := ucitajDok(db, pon)
	fa, _ := ucitajDok(db, faktura(t, 1000))
	if pd.Poziv == fa.Poziv {
		t.Error("predračun i faktura imaju isti poziv na broj")
	}
	// kupac placa 1200 po predracunu, pre avansnog racuna
	m(t, transakcija(func(x *sql.Tx) error {
		return upisiUplatu(x, &uplata{Datum: "2027-01-07", Smer: "U", Nacin: "banka", PartnerID: pi(1), Konto: "4300", Iznos: 120000})
	}))
	var id int64
	m(t, transakcija(func(x *sql.Tx) (e error) { id, e = kopiraj(x, pon, "AVR"); return }))
	a, _ := ucitajDok(db, id)
	a.Stavke[0].Cena = 10000000
	a.Datum, a.Promet = "2027-01-08", "2027-01-07"
	avr := nov(t, a)
	a, _ = ucitajDok(db, avr)
	jednako(t, "uplata se sama vezala", a.Otvoreno, 0)
	jednako(t, "PDV na avans", konto(t, "4720"), -20000)
	jednako(t, "primljeni avans neto", konto(t, "4300"), -100000)
	pre4700, pre2040 := konto(t, "4700"), konto(t, "2040")
	// konacna faktura iz predracuna sama nudi avans
	m(t, transakcija(func(x *sql.Tx) (e error) { id, e = kopiraj(x, pon, "FAK"); return }))
	k, _ := ucitajDok(db, id)
	if len(k.Avansi) != 1 || k.Avansi[0].Iznos != 120000 {
		t.Fatal("avans nije ponuđen", k.Avansi)
	}
	fak := nov(t, k)
	k, _ = ucitajDok(db, fak)
	jednako(t, "za uplatu", k.Otvoreno, 120000)
	jednako(t, "PDV avansa zatvoren", konto(t, "4720"), 0)
	jednako(t, "avans zatvoren", konto(t, "4300"), 0)
	jednako(t, "pun PDV na fakturi", konto(t, "4700")-pre4700, -40000)
	jednako(t, "kupac duguje ostatak", konto(t, "2040")-pre2040, 120000)
	ravnoteza(t)
	// knjiga izdatih = konta PDV-a
	kif, err := napraviIzvestaj("kif", url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}})
	m(t, err)
	jednako(t, "KIF = 4700+4720", kif.Zbir["p20"].(int64), -konto(t, "4700")-konto(t, "4720"))
	// XML
	x, err := napraviUBL(db, k)
	m(t, err)
	y, err := napraviUBL(db, a)
	m(t, err)
	for _, s := range []string{"<sbt:InvoicedPrepaymentAmount><cbc:ID>A-1/2027</cbc:ID>", `<cbc:PrepaidAmount currencyID="RSD">1200.00`, `<cbc:PayableAmount currencyID="RSD">1200.00`, "<cac:BillingReference>"} {
		if !strings.Contains(string(x), s) {
			t.Error("u XML-u konačne fakture nedostaje", s)
		}
	}
	if s := string(y); !strings.Contains(s, ">386<") || !strings.Contains(s, ">432<") || !strings.Contains(s, "<cbc:DueDate>2027-01-07") {
		t.Error("XML avansnog računa")
	}
	if p := os.Getenv("EF_XML"); p != "" {
		_ = os.WriteFile(p+"/konacna.xml", x, 0o644)
		_ = os.WriteFile(p+"/avansna.xml", y, 0o644)
	}
	// zastite
	if transakcija(func(x *sql.Tx) error { return storniraj(x, avr, "2027-01-20") }) == nil {
		t.Error("storniran iskorišćen avans")
	}
	if transakcija(func(x *sql.Tx) error { return obrisiUplatu(x, 1) }) == nil {
		t.Error("obrisana uplata iskorišćenog avansa")
	}
	if l, _ := slobodniAvansi(db, 1, 0); len(l) != 0 {
		t.Error("potrošen avans se i dalje nudi")
	}
	m(t, transakcija(func(x *sql.Tx) error { return storniraj(x, fak, "2027-01-20") }))
	if l, _ := slobodniAvansi(db, 1, 0); len(l) != 1 || l[0].Ostalo != 120000 {
		t.Error("avans nije oslobođen posle storna fakture")
	}
	kif, _ = napraviIzvestaj("kif", url.Values{"od": {"2027-01-01"}, "do": {"2027-01-31"}})
	jednako(t, "KIF posle storna", kif.Zbir["p20"].(int64), -konto(t, "4700")-konto(t, "4720"))
	ravnoteza(t)
	// delimicno koriscenje: 1000,01 pa ostatak
	for i, iz := range []int64{100001, 19999} {
		n := &dokument{Vrsta: "FAK", Datum: "2027-01-21", PartnerID: pi(1), Avansi: []avans{{ID: avr, Iznos: iz}}, Stavke: []stavka{{Naziv: "rad", JM: "sat", Kol: 1000, Cena: 20000000, Kat: "S20"}}}
		nov(t, n)
		ravnoteza(t)
		if i == 1 {
			jednako(t, "avans potrošen do kraja", konto(t, "4300"), 0)
			jednako(t, "PDV avansa do kraja", konto(t, "4720"), 0)
		}
	}
	if transakcija(func(x *sql.Tx) error {
		n := &dokument{Vrsta: "FAK", Datum: "2027-01-21", PartnerID: pi(1), Avansi: []avans{{ID: avr, Iznos: 1}}, Stavke: []stavka{{Naziv: "rad", JM: "sat", Kol: 1000, Cena: 20000000, Kat: "S20"}}}
		if e := sacuvajDok(x, n); e != nil {
			return e
		}
		return proknjizi(x, n.ID)
	}) == nil {
		t.Error("potrošen avans iskorišćen ponovo")
	}
}

func TestIzvod(t *testing.T) {
	pripremi(t)
	nabavka(t, "1234", 10000, 6000000) // 7200 duga dobavljacu
	f1 := faktura(t, 1000)             // 1905,00
	f2 := faktura(t, 1000)
	d1, _ := ucitajDok(db, f1)
	xmlIzv := `<?xml version="1.0" encoding="windows-1250"?><stmtrs><curdef>DIN</curdef><acctid>` + racun("160", "123456") + `</acctid><stmtnumber>7</stmtnumber><trnlist count="5">` +
		tr("credit", "1905.00", "NEKO DRUGI", "uplata", d1.Poziv) + tr("credit", "1905.00", "KUPAC & SIN", "po fakturi 2/2027", "") + tr("debit", "7200", "DOBAVLJAC", "roba", "1234") +
		tr("debit", "350.50", "BANKA", "Provizija za mesec", "") + tr("credit", "10", "NEPOZNAT", "?", "") + `</trnlist></stmtrs>`
	l, err := procitajIzvod([]byte(xmlIzv))
	m(t, err)
	z := &l[0]
	m(t, predlozi(db, z))
	if len(z.Stavke) != 5 {
		t.Fatal(len(z.Stavke))
	}
	s := z.Stavke
	if s[0].DokID == nil || *s[0].DokID != f1 || s[1].DokID == nil || *s[1].DokID != f2 || s[2].DokID == nil || s[3].Konto != "5530" || s[4].DokID != nil || s[4].Partner != nil {
		t.Errorf("predlozi: %+v", s)
	}
	var u []uplata
	for _, p := range s[:4] {
		u = append(u, uplata{Datum: p.Datum, Smer: p.Smer, Iznos: p.Iznos, DokID: p.DokID, PartnerID: p.Partner, Konto: p.Konto, Opis: p.Naziv, Izvod: p.Kljuc})
	}
	m(t, transakcija(func(x *sql.Tx) error { _, e := knjiziIzvod(x, u); return e }))
	jednako(t, "kupci", konto(t, "2040"), 0)
	jednako(t, "dobavljači", konto(t, "4350"), 0)
	jednako(t, "provizija", konto(t, "5530"), 35050)
	ravnoteza(t)
	// isti izvod drugi put
	l, _ = procitajIzvod([]byte(xmlIzv))
	m(t, predlozi(db, &l[0]))
	if !l[0].Stavke[0].Vec || l[0].Stavke[4].Vec {
		t.Error("dvostruki uvoz nije prepoznat")
	}
	if transakcija(func(x *sql.Tx) error { _, e := knjiziIzvod(x, u); return e }) == nil {
		t.Error("dvostruki uvoz prošao")
	}
	for _, los := range []string{"", "%PDF-1.7", "<a></a>", "<stmtrs><curdef>EUR</curdef></stmtrs>", "obican tekst\nred"} {
		if _, err := procitajIzvod([]byte(los)); err == nil {
			t.Error("prihvaćen pogrešan fajl", los)
		}
	}
}
func tr(smer, iz, ime, svrha, poziv string) string {
	return `<stmttrn><fitid></fitid><benefit>` + smer + `</benefit><payeeinfo><name>` + strings.ReplaceAll(ime, "&", "&amp;") + `</name></payeeinfo><dtposted>2027-01-15T00:00:00</dtposted><trnamt>` + iz + `</trnamt><purpose>` + svrha + `</purpose><payeerefnumber>` + poziv + `</payeerefnumber></stmttrn>`
}

// TestUzorciIzvoda radi nad javnim uzorcima banaka ako je zadat EF_IZVODI
func TestUzorciIzvoda(t *testing.T) {
	d := os.Getenv("EF_IZVODI")
	if d == "" {
		t.Skip("EF_IZVODI nije zadat")
	}
	for f, o := range map[string][3]int64{ // broj stavki, ulaz, izlaz
		"asseco/FXclientIzvod_v2.xml": {3, 1000100590, 0}, "asseco/pmtnotification_synthetic.xml": {1, 0, 10000},
		"halcom/prosireni.txt": {4, 1275019 + 616634 + 1475277, 300000000}, "halcom/20130806_00300457580_00141.txt": {4, 1275019 + 616634 + 1475277, 300000000},
		"rol/DinarskiIzvodPrimerXMLsredjeno.xml": {-1, 448389599, 188079805}} {
		b, err := os.ReadFile(filepath.Join(d, f))
		m(t, err)
		l, err := procitajIzvod(b)
		if err != nil {
			t.Error(f, err)
			continue
		}
		var u, i int64
		for _, s := range l[0].Stavke {
			if s.Smer == "U" {
				u += s.Iznos
			} else {
				i += s.Iznos
			}
		}
		if (o[0] >= 0 && int64(len(l[0].Stavke)) != o[0]) || u-i != o[1]-o[2] {
			t.Error(f, len(l[0].Stavke), u, i, "očekivano", o)
		}
		t.Log(f, l[0].Racun, len(l[0].Stavke), l[0].Stavke[len(l[0].Stavke)-1].Naziv)
	}
}

func TestNBS(t *testing.T) {
	s := `<tr><td data-title="&#x41D;азив корисника рачуна"><div><a><b>FIRMA &amp; DOO</b></a></div></td><td data-title="Матични број"><b> <a>20365099</a></b></td><td data-title="Порески број">105359737  </td>
<td data-title="Адреса">ULICA 1</td><td data-title="Место">BEOGRAD 3</td><td data-title="Рачун"><b>845-0000000404849-87</b></td><td data-title="Статус"><div><b> &#x423;кључен</b></div></td></tr>`
	r := nbsCitaj(s, "105359737")
	if r == nil || r["naziv"] != "FIRMA & DOO" || r["mb"] != "20365099" || r["mesto"] != "BEOGRAD" || len(r["racuni"].([]string)) != 1 {
		t.Error(r)
	}
	if nbsCitaj(s, "100002887") != nil {
		t.Error("vraćena pogrešna firma")
	}
}

func TestMejl(t *testing.T) {
	pripremi(t)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	sb := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, IsCA: true, BasicConstraintsValid: true}
	c, err := x509.CreateCertificate(rand.Reader, sb, sb, &k.PublicKey, k)
	m(t, err)
	cert, _ := x509.ParseCertificate(c)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{c}, PrivateKey: k}}})
	m(t, err)
	defer l.Close()
	stari := smtpTLS
	defer func() { smtpTLS = stari }()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	z, err := zakljucaj("tajna")
	m(t, err)
	for a, b := range map[string]string{"smtp_server": "localhost", "smtp_port": port, "smtp_korisnik": "ja@firma.rs", "smtp_lozinka": z} {
		m(t, upisiPostavku(db, a, b))
	}
	// server bez STARTTLS na obicnom portu: lozinka ne sme da ode
	o, _ := net.Listen("tcp", "127.0.0.1:0")
	_, op, _ := net.SplitHostPort(o.Addr().String())
	sve := make(chan string, 2)
	glumi := func(c net.Conn) {
		defer c.Close()
		r := bufio.NewReader(c)
		var b strings.Builder
		fmt.Fprint(c, "220 test\r\n")
		data := false
		for {
			x, err := r.ReadString('\n')
			if err != nil {
				break
			}
			b.WriteString(x)
			switch {
			case data && x == ".\r\n":
				data = false
				fmt.Fprint(c, "250 ok\r\n")
			case data:
			case strings.HasPrefix(x, "EHLO"):
				fmt.Fprint(c, "250-test\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(x, "AUTH"):
				fmt.Fprint(c, "235 ok\r\n")
			case strings.HasPrefix(x, "DATA"):
				data = true
				fmt.Fprint(c, "354 go\r\n")
			case strings.HasPrefix(x, "QUIT"):
				fmt.Fprint(c, "221 bye\r\n")
			default:
				fmt.Fprint(c, "250 ok\r\n")
			}
		}
		sve <- b.String()
	}
	go func() {
		c, e := o.Accept()
		if e == nil {
			glumi(c)
		}
	}()
	m(t, upisiPostavku(db, "smtp_port", op))
	if posalji(context.Background(), pismo{Za: "a@b.rs", Naslov: "x"}, "", nil) == nil {
		t.Error("poslato bez šifrovanja")
	}
	if s := <-sve; strings.Contains(s, "AUTH") {
		t.Error("lozinka je otišla nešifrovanom vezom")
	}
	// TLS: port 465 se prepoznaje po broju, pa se za test menja uslov kroz isti put
	c2, err := net.Dial("tcp", l.Addr().String())
	m(t, err)
	c2.Close()
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	smtpTLS = &tls.Config{RootCAs: pool}
	p := sastavi(adr("Firma Š", "ja@firma.rs"), adr("", "a@b.rs"), "Faktura č\r\nBcc: zlo@x.rs", "Zdravo ž", "f.pdf", []byte("%PDF"))
	if s := string(p); strings.Contains(s, "\r\nBcc:") || !strings.Contains(s, "application/pdf") || !strings.Contains(s, "=?utf-8?") {
		t.Error(s)
	}
	dir = func(s string) bool { return s == port }
	defer func() { dir = samo465 }()
	m(t, upisiPostavku(db, "smtp_port", port))
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			glumi(c)
		}
	}()
	m(t, posalji(context.Background(), pismo{Za: "a@b.rs", Naslov: "Test", Tekst: "Zdravo", Kopija: true}, "", nil))
	s := <-sve
	if !strings.Contains(s, "RCPT TO:<a@b.rs>") || !strings.Contains(s, "RCPT TO:<ja@firma.rs>") || !strings.Contains(s, "AUTH PLAIN") {
		s = <-sve
		if !strings.Contains(s, "RCPT TO:<a@b.rs>") {
			t.Error(s)
		}
	}
}

func adr(n, a string) *mail.Address { return &mail.Address{Name: n, Address: a} }

func TestMigracijaIzgledi(t *testing.T) {
	pripremi(t)
	// baza iz verzije 1.1 nema nove kolone
	for _, q := range []string{"DROP TABLE avansi", "DROP TABLE poslato", "ALTER TABLE dokumenti DROP COLUMN avans", "ALTER TABLE uplate DROP COLUMN izvod"} {
		_, err := db.Exec(q)
		m(t, err)
	}
	db.Close()
	m(t, otvoriBazu())
	nabavka(t, "A", 10000, 6000000)
	d, _ := ucitajDok(db, faktura(t, 1000))
	for i := range izgledi {
		b, err := htmlOd(d, i, "#ffe000")
		m(t, err)
		for _, x := range []string{d.Broj, "1.905,00", "data:image/png", "100000049", "Kupac &amp; Sin", "97 " + d.Poziv} {
			if !strings.Contains(string(b), x) {
				t.Error(i, "nema", x)
			}
		}
		if strings.Contains(string(b), "ZgotmplZ") {
			t.Error(i, "nebezbedan CSS odbijen")
		}
	}
	if a, b := boje("#ffe000"); a == "#ffffff" || b == "#ffe000" {
		t.Error("svetla boja nema kontrast", a, b)
	}
}
