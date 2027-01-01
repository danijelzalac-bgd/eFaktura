package main

// izvestaji.go - poslovne knjige i pregledi. Svaki izvestaj vraca kolone i redove,
// a prikaz, stampa i CSV rade isto za sve.

import "net/url"

type izvestaj struct {
	Naslov string     `json:"naslov"`
	Kolone [][]string `json:"kolone"` // kljuc, naslov, tip: t tekst, d datum, n novac, k kolicina, c cena
	Redovi []red      `json:"redovi"`
	Zbir   red        `json:"zbir"`
	Opis   string     `json:"opis"`
}

func c(k, n, t string) []string { return []string{k, n, t} }

func (z *izvestaj) saberi(k ...string) *izvestaj {
	z.Zbir = red{}
	for _, x := range k {
		var s int64
		for _, r := range z.Redovi {
			if v, ok := r[x].(int64); ok {
				s += v
			}
		}
		z.Zbir[x] = s
	}
	return z
}

// kumulativ dopisuje tekuce stanje u svaki red
func (z *izvestaj) kumulativ(pocetno int64, plus, minus, u string) {
	for _, r := range z.Redovi {
		a, _ := r[plus].(int64)
		b, _ := r[minus].(int64)
		pocetno += a - b
		r[u] = pocetno
	}
}

// pdvKnjiga: svaki dokument u svom periodu, a storno kao poseban red sa minusom na dan storna.
// Izdate se vode po datumu prometa, primljene po datumu dokumenta.
func pdvKnjiga(od, do string, izdate bool) ([]red, error) {
	v, dt := "'FAK','KO','AVR'", "d.promet"
	if !izdate {
		v, dt = "'UFK','UKO'", "d.datum"
	}
	ds, err := redovi(db, `SELECT d.id,`+dt+` datum,d.broj,d.vrsta,d.odbitak,d.status,d.storno_datum,p.naziv partner,p.pib FROM dokumenti d JOIN partneri p ON p.id=d.partner_id
		WHERE d.vrsta IN(`+v+`) AND d.status<>'nacrt' AND (`+dt+` BETWEEN ? AND ? OR (d.status='storniran' AND d.storno_datum BETWEEN ? AND ?)) ORDER BY 2,d.id`, od, do, od, do)
	if err != nil {
		return nil, err
	}
	out := []red{}
	for _, x := range ds {
		d, err := ucitajDok(db, x["id"].(int64))
		if err != nil {
			return nil, err
		}
		zn := int64(1)
		if d.Vrsta == "KO" || d.Vrsta == "UKO" {
			zn = -1
		}
		pravi := func(datum, broj string, z int64) red {
			r := red{"id": x["id"], "datum": datum, "broj": broj, "partner": x["partner"], "pib": x["pib"], "odbitak": x["odbitak"], "o20": int64(0), "p20": int64(0), "o10": int64(0), "p10": int64(0),
				"z": int64(0), "ost": int64(0), "ae20": int64(0), "ae10": int64(0), "ukupno": z * d.Zbir.Ukupno, "neodb": int64(0)}
			for _, g := range d.Zbir.Grupe {
				k := map[string]string{"S20": "o20", "S10": "o10", "AE20": "ae20", "AE10": "ae10", "Z": "z"}[g.Kat]
				if k == "" {
					k = "ost"
				}
				r[k] = r[k].(int64) + z*g.Osnovica
				if izdate || d.Odbitak {
					if g.Kat == "S20" {
						r["p20"] = z * g.PDV
					} else if g.Kat == "S10" {
						r["p10"] = z * g.PDV
					}
				} else {
					r["neodb"] = r["neodb"].(int64) + z*g.PDV
				}
			}
			return r
		}
		// iskorisceni avansi: PDV je vec obracunat na avansnom racunu, pa se ovde oduzima
		umanji := func(datum string, z int64) {
			for _, a := range d.Avansi {
				o, p := sumaGrupa(a.Grupe)
				k := *d
				k.Zbir = zbir{Grupe: a.Grupe, Ukupno: o + p}
				s := d
				d = &k
				out = append(out, pravi(datum, d.Broj+" (avans "+a.Broj+")", -z))
				d = s
			}
		}
		if dan := x["datum"].(string); dan >= od && dan <= do {
			out = append(out, pravi(dan, d.Broj, zn))
			umanji(dan, zn)
		}
		if d.Status == "storniran" && d.Storno >= od && d.Storno <= do {
			out = append(out, pravi(d.Storno, d.Broj+" (storno)", -zn))
			umanji(d.Storno, -zn)
		}
	}
	return out, nil
}

func napraviIzvestaj(ime string, q url.Values) (*izvestaj, error) {
	od, do, id := q.Get("od"), q.Get("do"), q.Get("id")
	if od == "" {
		od = "0000-01-01"
	}
	if do == "" {
		do = "9999-12-31"
	}
	z := &izvestaj{Zbir: red{}}
	var err error
	switch ime {
	case "kif", "kuf":
		z.Redovi, err = pdvKnjiga(od, do, ime == "kif")
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("broj", "Broj", "t"), c("partner", "Partner", "t"), c("pib", "PIB", "t"), c("o20", "Osnovica 20%", "n"), c("p20", "PDV 20%", "n"), c("o10", "Osnovica 10%", "n"), c("p10", "PDV 10%", "n"),
			c("ae20", "Obrnuto obr. 20%", "n"), c("ae10", "Obrnuto obr. 10%", "n"), c("z", "Oslob. sa pravom (Z)", "n"), c("ost", "Ostalo bez PDV", "n")}
		zb := []string{"o20", "p20", "o10", "p10", "ae20", "ae10", "z", "ost", "ukupno"}
		z.Naslov = "Knjiga izdatih računa"
		z.Opis = "Po datumu prometa, a avansni računi po datumu uplate."
		if ime == "kuf" {
			z.Naslov = "Knjiga primljenih računa"
			z.Opis = "Po datumu dokumenta."
			z.Kolone = append(z.Kolone, c("neodb", "Neodbitni PDV", "n"))
			zb = append(zb, "neodb")
		}
		z.Kolone = append(z.Kolone, c("ukupno", "Ukupno", "n"))
		z.saberi(zb...)
		// kolone koje su u celom periodu prazne se ne prikazuju
		kol := z.Kolone[:0:0]
		for _, k := range z.Kolone {
			prazna := k[0] == "ae20" || k[0] == "ae10" || k[0] == "z" || k[0] == "ost" || k[0] == "neodb"
			for _, r := range z.Redovi {
				if v, ok := r[k[0]].(int64); ok && v != 0 {
					prazna = false
				}
			}
			if !prazna {
				kol = append(kol, k)
			}
		}
		z.Kolone = kol
	case "pdv":
		iz, e := pdvKnjiga(od, do, true)
		if e != nil {
			return nil, e
		}
		ul, e := pdvKnjiga(od, do, false)
		if e != nil {
			return nil, e
		}
		s := func(l []red, k string, samoOdb bool) int64 {
			var x int64
			for _, r := range l {
				if samoOdb && r["odbitak"].(int64) != 1 {
					continue
				}
				x += r[k].(int64)
			}
			return x
		}
		// PDV na obrnuto obracunavanje racuna se po dokumentu, isto kao u knjizenju
		ae := func(k string, st int64, samoOdb bool) int64 {
			var x int64
			for _, r := range ul {
				if !samoOdb || r["odbitak"].(int64) == 1 {
					x += podeli(puta(r[k].(int64), st), 100)
				}
			}
			return x
		}
		ae20, ae10, oae20, oae10 := ae("ae20", 20, false), ae("ae10", 10, false), ae("ae20", 20, true), ae("ae10", 10, true)
		dug := s(iz, "p20", false) + s(iz, "p10", false) + ae20 + ae10
		odb := s(ul, "p20", false) + s(ul, "p10", false) + oae20 + oae10
		r := func(o string, a, b any) { z.Redovi = append(z.Redovi, red{"opis": o, "osn": a, "pdv": b}) }
		z.Naslov = "Rekapitulacija PDV-a"
		z.Opis = "Pomoćni obračun iz unetih dokumenata. Ne sadrži uvoz, date avanse, maloprodaju ni sopstvenu potrošnju."
		z.Kolone = [][]string{c("opis", "Opis", "t"), c("osn", "Osnovica", "n"), c("pdv", "PDV", "n")}
		r("Promet po stopi 20%", s(iz, "o20", false), s(iz, "p20", false))
		r("Promet po stopi 10%", s(iz, "o10", false), s(iz, "p10", false))
		r("Nabavke gde je kupac poreski dužnik, 20%", s(ul, "ae20", false), ae20)
		r("Nabavke gde je kupac poreski dužnik, 10%", s(ul, "ae10", false), ae10)
		r("Promet gde je kupac poreski dužnik (bez PDV)", s(iz, "ae20", false)+s(iz, "ae10", false), nil)
		r("Oslobođeno sa pravom na odbitak (Z)", s(iz, "z", false), nil)
		r("Ostali promet bez PDV", s(iz, "ost", false), nil)
		z.Redovi = append(z.Redovi, red{"opis": "UKUPNO OBRAČUNATI PDV", "osn": nil, "pdv": dug, "_b": true})
		r("Prethodni porez 20%", s(ul, "o20", true), s(ul, "p20", true))
		r("Prethodni porez 10%", s(ul, "o10", true), s(ul, "p10", true))
		r("Prethodni porez, obrnuto obračunavanje", s(ul, "ae20", true)+s(ul, "ae10", true), oae20+oae10)
		z.Redovi = append(z.Redovi, red{"opis": "UKUPNO PRETHODNI POREZ", "osn": nil, "pdv": odb, "_b": true})
		if dug >= odb {
			z.Redovi = append(z.Redovi, red{"opis": "ZA UPLATU", "osn": nil, "pdv": dug - odb, "_b": true})
		} else {
			z.Redovi = append(z.Redovi, red{"opis": "ZA POVRAĆAJ ILI KREDIT", "osn": nil, "pdv": odb - dug, "_b": true})
		}
	case "kpo":
		z.Naslov = "KPO knjiga"
		z.Opis = "Knjiga o ostvarenom prometu paušalno oporezovanih obveznika."
		z.Kolone = [][]string{c("rb", "R. br.", "t"), c("datum", "Datum", "d"), c("opis", "Datum i opis knjiženja", "t"), c("roba", "Prihodi od prodaje proizvoda", "n"), c("usl", "Prihodi od izvršenih usluga", "n"), c("svega", "Svega prihodi", "n")}
		z.Redovi, err = redovi(db, `WITH t AS(
			SELECT d.id,d.datum dat,d.broj,d.vrsta,CASE d.vrsta WHEN 'KO' THEN -1 ELSE 1 END z FROM dokumenti d WHERE d.vrsta IN('FAK','KO') AND d.status<>'nacrt'
			UNION ALL SELECT d.id,d.storno_datum,d.broj||' (storno)',d.vrsta,CASE d.vrsta WHEN 'KO' THEN 1 ELSE -1 END FROM dokumenti d WHERE d.vrsta IN('FAK','KO') AND d.status='storniran')
			SELECT t.id,t.dat datum,CASE t.vrsta WHEN 'KO' THEN 'Knjižno odobrenje ' ELSE 'Faktura ' END||t.broj||', '||p.naziv opis,
			t.z*COALESCE((SELECT SUM(s.osnovica) FROM stavke s JOIN artikli a ON a.id=s.artikal_id AND a.roba=1 WHERE s.dok_id=t.id),0) roba,
			t.z*COALESCE((SELECT SUM(s.osnovica) FROM stavke s LEFT JOIN artikli a ON a.id=s.artikal_id WHERE s.dok_id=t.id AND COALESCE(a.roba,0)=0),0) usl
			FROM t JOIN dokumenti d ON d.id=t.id JOIN partneri p ON p.id=d.partner_id WHERE t.dat BETWEEN ? AND ? ORDER BY t.dat,t.id`, od, do)
		for i, r := range z.Redovi {
			r["rb"] = int64(i + 1)
			r["svega"] = r["roba"].(int64) + r["usl"].(int64)
		}
		z.saberi("roba", "usl", "svega")
	case "otvorene":
		z.Naslov = "Otvorene stavke"
		z.Opis = "Neplaćene izdate i primljene fakture na današnji dan. Uplate bez izabrane fakture vide se samo u kartici partnera."
		z.Kolone = [][]string{c("smer", "Vrsta", "t"), c("partner", "Partner", "t"), c("broj", "Broj", "t"), c("datum", "Datum", "d"), c("rok", "Rok", "d"), c("kasni", "Kasni dana", "t"), c("ukupno", "Iznos", "n"), c("otv", "Otvoreno", "n")}
		dan := sada().Format("2006-01-02")
		z.Redovi, err = redovi(db, `SELECT * FROM(SELECT d.id,CASE d.vrsta WHEN 'FAK' THEN 'Potraživanje' ELSE 'Obaveza' END smer,p.naziv partner,d.broj,d.datum,d.rok,
			CASE WHEN d.rok<? THEN CAST(julianday(?)-julianday(d.rok) AS INTEGER) END kasni,d.ukupno,
			`+sqlOtvoreno+` otv
			FROM dokumenti d JOIN partneri p ON p.id=d.partner_id WHERE d.status='proknjizen' AND d.vrsta IN('FAK','UFK')) WHERE otv<>0 ORDER BY smer DESC,rok`, dan, dan)
	case "partner":
		z.Naslov = "Kartica partnera"
		var poc int64
		if poc, err = broj(db, `SELECT SUM(k.dug-k.pot) FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE k.partner_id=? AND n.datum<?`, id, od); err != nil {
			return nil, err
		}
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("opis", "Opis", "t"), c("konto", "Konto", "t"), c("dug", "Duguje", "n"), c("pot", "Potražuje", "n"), c("saldo", "Saldo", "n")}
		z.Redovi, err = redovi(db, `SELECT n.dok_id id,n.datum,n.opis,k.konto,k.dug,k.pot FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE k.partner_id=? AND n.datum BETWEEN ? AND ? ORDER BY n.datum,n.id`, id, od, do)
		z.kumulativ(poc, "dug", "pot", "saldo")
		z.saberi("dug", "pot")
		z.Opis = "Početni saldo " + dinara(poc) + ". Pozitivan saldo znači da partner duguje tebi."
		z.Zbir["saldo"] = poc + z.Zbir["dug"].(int64) - z.Zbir["pot"].(int64)
	case "lager":
		z.Naslov = "Lager lista"
		z.Kolone = [][]string{c("sifra", "Šifra", "t"), c("naziv", "Naziv", "t"), c("jm", "JM", "t"), c("kol", "Stanje", "k"), c("prosek", "Prosečna nabavna", "c"), c("vrednost", "Nabavna vrednost", "n"), c("cena", "Prodajna cena", "c"), c("upoz", "", "t")}
		z.Redovi, err = redovi(db, `SELECT a.id,a.sifra,a.naziv,a.jm,a.cena,a.minimum,COALESCE(SUM(k.kol),0) kol,COALESCE(SUM(k.vrednost),0) vrednost FROM artikli a LEFT JOIN kretanja k ON k.artikal_id=a.id AND k.datum<=? WHERE a.roba=1
			GROUP BY a.id HAVING a.aktivan=1 OR COALESCE(SUM(k.kol),0)<>0 ORDER BY a.naziv COLLATE NOCASE`, do)
		for _, r := range z.Redovi {
			k := r["kol"].(int64)
			r["prosek"] = int64(0)
			if k > 0 {
				r["prosek"] = podeli(puta(r["vrednost"].(int64), 100000), k)
			}
			if k < r["minimum"].(int64) {
				r["upoz"] = "ispod minimuma"
			}
		}
		z.saberi("vrednost")
	case "artikal":
		z.Naslov = "Kartica artikla"
		var pk, pv int64
		if err = db.QueryRow("SELECT COALESCE(SUM(kol),0),COALESCE(SUM(vrednost),0) FROM kretanja WHERE artikal_id=? AND datum<?", id, od).Scan(&pk, &pv); err != nil {
			return nil, err
		}
		z.Opis = "Početno stanje " + kolicina(pk) + "."
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("opis", "Dokument", "t"), c("ulaz", "Ulaz", "k"), c("izlaz", "Izlaz", "k"), c("stanje", "Stanje", "k"), c("vrednost", "Vrednost", "n")}
		z.Redovi, err = redovi(db, `SELECT d.id,k.datum,CASE WHEN d.status='storniran' AND k.id>(SELECT MIN(id) FROM kretanja x WHERE x.dok_id=d.id AND x.artikal_id=k.artikal_id) THEN 'Storno ' ELSE '' END||d.vrsta||' '||d.broj opis,
			MAX(k.kol,0) ulaz,MAX(-k.kol,0) izlaz,k.vrednost FROM kretanja k JOIN dokumenti d ON d.id=k.dok_id WHERE k.artikal_id=? AND k.datum BETWEEN ? AND ? ORDER BY k.datum,k.id`, id, od, do)
		z.kumulativ(pk, "ulaz", "izlaz", "stanje")
		z.saberi("ulaz", "izlaz", "vrednost")
		z.Zbir["vrednost"] = z.Zbir["vrednost"].(int64) + pv
		z.Zbir["stanje"] = pk + z.Zbir["ulaz"].(int64) - z.Zbir["izlaz"].(int64)
	case "blagajna":
		z.Naslov = "Dnevnik blagajne"
		var poc int64
		if poc, err = broj(db, `SELECT SUM(k.dug-k.pot) FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE k.konto='2430' AND n.datum<?`, od); err != nil {
			return nil, err
		}
		z.Opis = "Početno stanje " + dinara(poc) + "."
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("opis", "Opis", "t"), c("dug", "Primljeno", "n"), c("pot", "Izdato", "n"), c("saldo", "Stanje", "n")}
		z.Redovi, err = redovi(db, `SELECT n.datum,n.opis,k.dug,k.pot FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE k.konto='2430' AND n.datum BETWEEN ? AND ? ORDER BY n.datum,n.id`, od, do)
		z.kumulativ(poc, "dug", "pot", "saldo")
		z.saberi("dug", "pot")
		z.Zbir["saldo"] = poc + z.Zbir["dug"].(int64) - z.Zbir["pot"].(int64)
	case "bilans":
		z.Naslov = "Bruto bilans"
		z.Kolone = [][]string{c("konto", "Konto", "t"), c("naziv", "Naziv", "t"), c("dug", "Duguje", "n"), c("pot", "Potražuje", "n"), c("sd", "Saldo duguje", "n"), c("sp", "Saldo potražuje", "n")}
		z.Redovi, err = redovi(db, `SELECT konto,naziv,dug,pot,MAX(dug-pot,0) sd,MAX(pot-dug,0) sp FROM(SELECT k.konto,o.naziv,SUM(k.dug) dug,SUM(k.pot) pot FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id JOIN konta o ON o.konto=k.konto
			WHERE n.datum BETWEEN ? AND ? GROUP BY k.konto) ORDER BY konto`, od, do)
		z.saberi("dug", "pot", "sd", "sp")
	case "konto":
		z.Naslov = "Kartica konta " + id
		var poc int64
		if poc, err = broj(db, `SELECT SUM(k.dug-k.pot) FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id WHERE k.konto=? AND n.datum<?`, id, od); err != nil {
			return nil, err
		}
		z.Opis = "Početni saldo " + dinara(poc) + "."
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("nalog", "Nalog", "t"), c("opis", "Opis", "t"), c("partner", "Partner", "t"), c("dug", "Duguje", "n"), c("pot", "Potražuje", "n"), c("saldo", "Saldo", "n")}
		z.Redovi, err = redovi(db, `SELECT n.dok_id id,n.datum,n.broj||'/'||n.god nalog,n.opis,COALESCE(p.naziv,'') partner,k.dug,k.pot FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id LEFT JOIN partneri p ON p.id=k.partner_id
			WHERE k.konto=? AND n.datum BETWEEN ? AND ? ORDER BY n.datum,n.id,k.id`, id, od, do)
		z.kumulativ(poc, "dug", "pot", "saldo")
		z.saberi("dug", "pot")
		z.Zbir["saldo"] = poc + z.Zbir["dug"].(int64) - z.Zbir["pot"].(int64)
	case "dnevnik":
		z.Naslov = "Dnevnik knjiženja"
		z.Kolone = [][]string{c("datum", "Datum", "d"), c("nalog", "Nalog", "t"), c("opis", "Opis", "t"), c("konto", "Konto", "t"), c("naziv", "Naziv konta", "t"), c("partner", "Partner", "t"), c("dug", "Duguje", "n"), c("pot", "Potražuje", "n")}
		z.Redovi, err = redovi(db, `SELECT n.dok_id id,CASE WHEN n.dok_id IS NULL AND n.uplata_id IS NULL THEN n.id END rucni,n.datum,n.broj||'/'||n.god nalog,n.opis,k.konto,o.naziv,COALESCE(p.naziv,'') partner,k.dug,k.pot
			FROM knjizenja k JOIN nalozi n ON n.id=k.nalog_id JOIN konta o ON o.konto=k.konto LEFT JOIN partneri p ON p.id=k.partner_id WHERE n.datum BETWEEN ? AND ? ORDER BY n.datum,n.id,k.id`, od, do)
		z.saberi("dug", "pot")
	default:
		return nil, greska("Nepoznat izveštaj.")
	}
	if err != nil {
		return nil, err
	}
	if z.Redovi == nil {
		z.Redovi = []red{}
	}
	return z, nil
}
