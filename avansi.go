package main

// avansi.go - avansni racuni i njihovo odbijanje na konacnoj fakturi.
//
// Tok: novac stigne (konto 4300) -> avansni racun obracuna PDV na avans (4300 / 4720, 4730)
//      -> konacna faktura ima pun iznos, a iskorisceni avans umanjuje PDV i iznos za uplatu.

import (
	"database/sql"
	"encoding/json"
)

type avans struct {
	ID     int64   `json:"id"`    // avansni racun
	Iznos  int64   `json:"iznos"` // iskorisceno, sa PDV-om
	Broj   string  `json:"broj"`
	Datum  string  `json:"datum"`
	Grupe  []grupa `json:"grupe"`
	Ostalo int64   `json:"ostalo"` // jos raspolozivo na avansnom racunu (bez ove fakture)
}

// avansStanje vraca iznos avansnog racuna po grupama PDV-a, umanjen za vec iskorisceno na drugim fakturama
func avansStanje(u upit, avansID, osimFakture int64) ([]grupa, error) {
	d, err := ucitajDokOsnovno(u, avansID)
	if err != nil {
		return nil, err
	}
	g := append([]grupa(nil), d.Zbir.Grupe...)
	rs, err := redovi(u, `SELECT a.grupe FROM avansi a JOIN dokumenti d ON d.id=a.faktura_id WHERE a.avans_id=? AND a.faktura_id<>? AND d.status='proknjizen'`, avansID, osimFakture)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		var x []grupa
		if err := json.Unmarshal([]byte(r["grupe"].(string)), &x); err != nil {
			return nil, err
		}
		for _, y := range x {
			for i := range g {
				if g[i].Kat == y.Kat && g[i].Razlog == y.Razlog {
					g[i].Osnovica -= y.Osnovica
					g[i].PDV -= y.PDV
				}
			}
		}
	}
	return g, nil
}

func sumaGrupa(g []grupa) (osn, pdv int64) {
	for _, x := range g {
		osn += x.Osnovica
		pdv += x.PDV
	}
	return
}

// rasporediAvans deli iznos avansa (sa PDV-om) na osnovicu i PDV po grupama
func rasporediAvans(st []grupa, iznos int64) ([]grupa, error) {
	o, p := sumaGrupa(st)
	if iznos <= 0 || iznos > o+p {
		return nil, greska("Iskorišćeni avans mora biti veći od nule i najviše %s.", dinara(o+p))
	}
	if iznos == o+p {
		out := []grupa{}
		for _, g := range st {
			if g.Osnovica != 0 || g.PDV != 0 {
				out = append(out, g)
			}
		}
		return out, nil
	}
	var g *grupa
	for i := range st {
		if st[i].Osnovica+st[i].PDV > 0 {
			if g != nil {
				return nil, greska("Avansni račun ima više poreskih stopa, pa mora da se iskoristi ceo preostali iznos (%s).", dinara(o+p))
			}
			g = &st[i]
		}
	}
	x := grupa{Kat: g.Kat, Razlog: g.Razlog}
	x.Osnovica = podeli(puta(iznos, 100), 100+kategorije[g.Kat])
	x.PDV = iznos - x.Osnovica
	if x.PDV > g.PDV { // ostatak posle zaokruzivanja ne sme da predje raspolozivo
		x.PDV = g.PDV
		x.Osnovica = iznos - x.PDV
	}
	return []grupa{x}, nil
}

func ucitajAvanse(u upit, d *dokument) error {
	d.Avansi = []avans{}
	rs, err := redovi(u, "SELECT a.avans_id,a.iznos,a.grupe,d.broj,d.datum FROM avansi a JOIN dokumenti d ON d.id=a.avans_id WHERE a.faktura_id=? ORDER BY d.datum,d.id", d.ID)
	if err != nil {
		return err
	}
	for _, r := range rs {
		a := avans{ID: r["avans_id"].(int64), Iznos: r["iznos"].(int64), Broj: r["broj"].(string), Datum: r["datum"].(string)}
		st, err := avansStanje(u, a.ID, d.ID)
		if err != nil {
			return err
		}
		o, p := sumaGrupa(st)
		a.Ostalo = o + p
		if d.Status == "nacrt" {
			a.Grupe, _ = rasporediAvans(st, a.Iznos)
		} else if err := json.Unmarshal([]byte(r["grupe"].(string)), &a.Grupe); err != nil {
			return err
		}
		d.Avans += a.Iznos
		d.Avansi = append(d.Avansi, a)
	}
	return nil
}

// sacuvajAvanse upisuje izbor avansa na nacrt fakture
func sacuvajAvanse(tx *sql.Tx, d *dokument) error {
	if _, err := tx.Exec("DELETE FROM avansi WHERE faktura_id=?", d.ID); err != nil {
		return err
	}
	if d.Vrsta != "FAK" {
		return nil
	}
	for _, a := range d.Avansi {
		if a.Iznos == 0 {
			continue
		}
		if _, err := tx.Exec("INSERT INTO avansi(faktura_id,avans_id,iznos) VALUES(?,?,?)", d.ID, a.ID, a.Iznos); err != nil {
			return greska("Avansni račun je izabran dva puta ili ne postoji.")
		}
	}
	return nil
}

// knjiziAvanse proverava i zakljucava iskoriscene avanse pri knjizenju konacne fakture
func knjiziAvanse(tx *sql.Tx, d *dokument, dodaj func(string, *int64, int64, int64)) (int64, error) {
	var ukupno int64
	pokriveno := map[[2]string]int64{}
	pokrivenPDV := map[[2]string]int64{}
	for i := range d.Avansi {
		a := &d.Avansi[i]
		r, err := ucitajDok(tx, a.ID)
		if err != nil {
			return 0, err
		}
		if r.Vrsta != "AVR" || r.Status != "proknjizen" || r.PartnerID == nil || *r.PartnerID != *d.PartnerID {
			return 0, greska("Avansni račun mora biti proknjižen i izdat istom kupcu.")
		}
		if r.Otvoreno != 0 {
			return 0, greska("Avansni račun %s nije evidentiran kao plaćen (otvoreno %s).", r.Broj, dinara(r.Otvoreno))
		}
		st, err := avansStanje(tx, a.ID, d.ID)
		if err != nil {
			return 0, err
		}
		if a.Grupe, err = rasporediAvans(st, a.Iznos); err != nil {
			return 0, greska("Avansni račun %s: %v", r.Broj, err)
		}
		for _, g := range a.Grupe {
			k := [2]string{g.Kat, g.Razlog}
			pokriveno[k] += g.Osnovica
			pokrivenPDV[k] += g.PDV
			if g.Kat == "S20" {
				dodaj("4720", nil, g.PDV, 0)
			} else if g.Kat == "S10" {
				dodaj("4730", nil, g.PDV, 0)
			}
			dodaj("4300", nil, 0, g.PDV)
		}
		dodaj("4300", d.PartnerID, a.Iznos, 0)
		dodaj("2040", d.PartnerID, 0, a.Iznos)
		js, _ := json.Marshal(a.Grupe)
		if _, err := tx.Exec("UPDATE avansi SET grupe=? WHERE faktura_id=? AND avans_id=?", string(js), d.ID, a.ID); err != nil {
			return 0, err
		}
		ukupno += a.Iznos
	}
	for k, v := range pokriveno {
		ok := false
		for _, g := range d.Zbir.Grupe {
			// tolerancija od 1 pare na PDV zbog zaokruzivanja
			ok = ok || (g.Kat == k[0] && g.Razlog == k[1] && v <= g.Osnovica && pokrivenPDV[k] <= g.PDV+1)
		}
		if !ok {
			return 0, greska("Avans po stopi %s je veći od iznosa te stope na fakturi. Smanji iskorišćeni iznos ili proveri stope.", k[0])
		}
	}
	if ukupno > d.Zbir.Ukupno {
		return 0, greska("Iskorišćeni avansi su veći od fakture.")
	}
	return ukupno, nil
}

// umanjeneGrupe: PDV fakture umanjen za iskoriscene avanse
func (d *dokument) umanjeneGrupe() []grupa {
	out := append([]grupa(nil), d.Zbir.Grupe...)
	for _, a := range d.Avansi {
		for _, x := range a.Grupe {
			for i := range out {
				if out[i].Kat == x.Kat && out[i].Razlog == x.Razlog {
					out[i].Osnovica -= x.Osnovica
					out[i].PDV -= x.PDV
				}
			}
		}
	}
	return out
}

// slobodniAvansi: placeni avansni racuni kupca koji nisu potpuno iskorisceni
func slobodniAvansi(u upit, partner, faktura int64) ([]avans, error) {
	rs, err := redovi(u, "SELECT id,broj,datum FROM dokumenti WHERE vrsta='AVR' AND status='proknjizen' AND partner_id=? ORDER BY datum,id", partner)
	if err != nil {
		return nil, err
	}
	out := []avans{}
	for _, r := range rs {
		id := r["id"].(int64)
		if n, err := otvoreno(u, id); err != nil {
			return nil, err
		} else if n != 0 {
			continue
		}
		st, err := avansStanje(u, id, faktura)
		if err != nil {
			return nil, err
		}
		if o, p := sumaGrupa(st); o+p > 0 {
			out = append(out, avans{ID: id, Broj: r["broj"].(string), Datum: r["datum"].(string), Ostalo: o + p})
		}
	}
	return out, nil
}
