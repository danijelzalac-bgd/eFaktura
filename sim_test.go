package main

import (
	"database/sql"
	"fmt"
	"math/rand"
	"net/url"
	"testing"
	"time"
)

// TestSimulacija: nasumican rad kroz celu godinu. Posle svakog koraka knjige moraju da se slazu.
func TestSimulacija(t *testing.T) {
	n := int64(30)
	if testing.Short() {
		n = 6
	}
	for seme := int64(1); seme <= n; seme++ {
		t.Run(fmt.Sprint(seme), func(t *testing.T) { simuliraj(t, seme) })
	}
}

func simuliraj(t *testing.T, seme int64) {
	pripremi(t)
	r := rand.New(rand.NewSource(seme))
	if seme%3 == 0 {
		m(t, upisiPostavku(db, "minus", "1"))
	}
	_, err := db.Exec("INSERT INTO artikli(id,sifra,naziv,jm,cena,kat,roba) VALUES(3,'3','Kabl','m',1234567,'S10',1)")
	m(t, err)
	tx := func(f func(*sql.Tx) error) bool {
		err := transakcija(f)
		if err != nil {
			if _, ok := err.(poruka); !ok {
				t.Fatalf("neočekivana greška: %v", err)
			}
		}
		return err == nil
	}
	dan := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	rnd := func(n int64) int64 { return 1 + r.Int63n(n) }
	bilo := func(vrsta, status string) int64 {
		l, _ := redovi(db, "SELECT id FROM dokumenti WHERE vrsta=? AND status=?", vrsta, status)
		if len(l) == 0 {
			return 0
		}
		return l[r.Intn(len(l))]["id"].(int64)
	}
	uspeh := map[string]int{}
	for k := 0; k < 400; k++ {
		dan = dan.Add(time.Duration(r.Intn(21)) * time.Hour)
		sada = func() time.Time { return dan }
		d := dan.Format("2006-01-02")
		st := func(ul bool) (s []stavka) {
			for i := int64(0); i < rnd(4); i++ {
				a := rnd(3)
				x := stavka{ArtikalID: &a, Naziv: fmt.Sprint("a", a), JM: "kom", Kol: kolc(r), Cena: rnd(99999999), Rabat: r.Int63n(3) * rnd(3000), Kat: []string{"S20", "S10", "S20", "AE20", "Z"}[r.Intn(5)]}
				if x.Kat == "AE20" || x.Kat == "Z" {
					x.Razlog = "PDV-RS-10-2-3"
				}
				if ul {
					x.Kol *= 2
				}
				s = append(s, x)
			}
			return
		}
		vr := []string{"UFK", "FAK", "FAK", "KO", "STO", "STO", "UPL", "UPL", "KOR", "PON", "AVR", "KON", "UKO", "BRI"}[r.Intn(14)]
		ok := false
		switch vr {
		case "UFK", "UKO", "FAK", "PON":
			p := int64(1)
			if vr[0] == 'U' {
				p = 2
			}
			x := &dokument{Vrsta: vr, Datum: d, Promet: d, Rok: d, PartnerID: &p, Odbitak: r.Intn(4) > 0, Stavke: st(vr == "UFK")}
			if vr[0] == 'U' {
				x.Broj = fmt.Sprint(vr, k)
			}
			ok = tx(func(q *sql.Tx) error {
				if e := sacuvajDok(q, x); e != nil {
					return e
				}
				return proknjizi(q, x.ID)
			})
		case "KOR":
			a := []int64{1, 3}[r.Intn(2)]
			x := &dokument{Vrsta: "KOR", Datum: d, Stavke: []stavka{{ArtikalID: &a, Naziv: "k", JM: "kom", Kol: kolc(r) * (1 - 2*r.Int63n(2)), Cena: rnd(5000000), Kat: "S20"}}}
			ok = tx(func(q *sql.Tx) error {
				if e := sacuvajDok(q, x); e != nil {
					return e
				}
				return proknjizi(q, x.ID)
			})
		case "KO", "AVR", "KON":
			iz, u := "FAK", vr
			if vr != "KO" {
				iz = "PON"
			}
			if vr == "KON" {
				u = "FAK"
			}
			if id := bilo(iz, "proknjizen"); id != 0 {
				ok = tx(func(q *sql.Tx) error {
					n, e := kopiraj(q, id, u)
					if e != nil {
						return e
					}
					x, e := ucitajDok(q, n)
					if e != nil {
						return e
					}
					if vr == "KO" {
						x.Stavke = x.Stavke[:rnd(int64(len(x.Stavke)))]
						for i := range x.Stavke {
							x.Stavke[i].Kol = rnd(x.Stavke[i].Kol)
						}
					}
					if vr == "AVR" {
						x.Stavke = x.Stavke[:1]
						x.Stavke[0].Cena = rnd(x.Stavke[0].Cena + 1)
					}
					if vr == "KON" && len(x.Avansi) > 0 && r.Intn(2) == 0 {
						x.Avansi[0].Iznos = rnd(x.Avansi[0].Iznos)
					}
					if e := sacuvajDok(q, x); e != nil {
						return e
					}
					if e := proknjizi(q, n); e != nil {
						return e
					}
					if vr == "AVR" && x.Zbir.Ukupno > 0 {
						y, _ := ucitajDok(q, n)
						if y.Otvoreno > 0 {
							return upisiUplatu(q, &uplata{Datum: d, Smer: "U", Nacin: "banka", DokID: &n, Iznos: y.Otvoreno})
						}
					}
					return nil
				})
			}
		case "STO":
			if id := bilo([]string{"FAK", "UFK", "KO", "AVR", "UKO", "KOR"}[r.Intn(6)], "proknjizen"); id != 0 {
				ok = tx(func(q *sql.Tx) error { return storniraj(q, id, d) })
			}
		case "UPL":
			v, s := "FAK", "U"
			if r.Intn(2) == 0 {
				v, s = "UFK", "I"
			}
			if id := bilo(v, "proknjizen"); id != 0 {
				x, _ := ucitajDok(db, id)
				if x.Otvoreno > 0 {
					ok = tx(func(q *sql.Tx) error {
						return upisiUplatu(q, &uplata{Datum: d, Smer: s, Nacin: []string{"banka", "gotovina"}[r.Intn(2)], DokID: &id, Iznos: rnd(x.Otvoreno)})
					})
				}
			}
		case "BRI":
			if l, _ := redovi(db, "SELECT id FROM uplate ORDER BY id DESC LIMIT 1"); len(l) > 0 {
				ok = tx(func(q *sql.Tx) error { return obrisiUplatu(q, l[0]["id"].(int64)) })
			}
		}
		if ok {
			uspeh[vr]++
		}
		provera(t, k, vr)
		if t.Failed() {
			return
		}
	}
	// zbir po godini iz knjiga PDV-a mora da bude jednak kontima
	q := url.Values{"od": {"2027-01-01"}, "do": {"2029-12-31"}}
	kif, err := napraviIzvestaj("kif", q)
	m(t, err)
	kuf, err := napraviIzvestaj("kuf", q)
	m(t, err)
	pdv, err := napraviIzvestaj("pdv", q)
	m(t, err)
	k := func(x string) int64 { return konto(t, x) }
	dug := -k("4700") - k("4710") - k("4720") - k("4730")
	pre := k("2700") + k("2710")
	z := map[string]int64{}
	for _, x := range pdv.Redovi {
		if v, ok := x["pdv"].(int64); ok {
			z[x["opis"].(string)] = v
		}
	}
	jednako(t, "obračunati PDV = konta", z["UKUPNO OBRAČUNATI PDV"], dug)
	jednako(t, "prethodni PDV = konta", z["UKUPNO PRETHODNI POREZ"], pre)
	_ = kif
	_ = kuf
	// brojevi faktura bez rupa i duplikata
	for _, v := range []string{"FAK", "KO", "AVR", "PON"} {
		l, _ := redovi(db, "SELECT god,COUNT(*) n,MAX(redni) m,COUNT(DISTINCT broj) b FROM dokumenti WHERE vrsta=? AND status<>'nacrt' GROUP BY god", v)
		for _, x := range l {
			if x["n"] != x["m"] || x["n"] != x["b"] {
				t.Error(v, "rupa ili duplikat u brojevima", x)
			}
		}
	}
	t.Log(uspeh)
}

// kolc: uglavnom mali celi brojevi, da bi zaliha cesto padala tacno na nulu
func kolc(r *rand.Rand) int64 {
	if r.Intn(4) == 0 {
		return 1 + r.Int63n(9000)
	}
	return 1000 * (1 + r.Int63n(5))
}

func provera(t *testing.T, k int, vr string) {
	t.Helper()
	g := func(ime, q string) {
		n, err := broj(db, q)
		m(t, err)
		if n != 0 {
			t.Errorf("korak %d (%s): %s = %d", k, vr, ime, n)
		}
	}
	g("nalozi u ravnoteži", "SELECT COUNT(*) FROM(SELECT 1 FROM knjizenja GROUP BY nalog_id HAVING SUM(dug)<>SUM(pot))")
	g("1320 = zalihe", "SELECT COALESCE((SELECT SUM(dug-pot) FROM knjizenja WHERE konto='1320'),0)-COALESCE((SELECT SUM(vrednost) FROM kretanja),0)")
	g("vrednost bez robe", "SELECT COUNT(*) FROM(SELECT 1 FROM kretanja GROUP BY artikal_id HAVING SUM(kol)=0 AND SUM(vrednost)<>0)")
	if postavka(db, "minus") != "1" {
		g("negativna zaliha", "SELECT COUNT(*) FROM(SELECT 1 FROM kretanja GROUP BY artikal_id HAVING SUM(kol)<0 OR SUM(vrednost)<0)")
	}
	g("kupci = otvoreno", "SELECT COALESCE((SELECT SUM(dug-pot) FROM knjizenja WHERE konto='2040'),0)-COALESCE((SELECT SUM("+sqlOtvoreno+") FROM dokumenti d WHERE d.vrsta='FAK' AND d.status='proknjizen'),0)")
	g("preplaćen avans", "SELECT COUNT(*) FROM dokumenti a WHERE a.vrsta='AVR' AND (SELECT COALESCE(SUM(x.iznos),0) FROM avansi x JOIN dokumenti f ON f.id=x.faktura_id AND f.status='proknjizen' WHERE x.avans_id=a.id)>a.ukupno")
}
