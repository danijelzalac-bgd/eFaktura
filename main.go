// eFaktura - fakturisanje, zalihe i knjige za mala preduzeca u Srbiji.
// Jedan exe: lokalni server na 127.0.0.1 + prozor u Edge-u. Nista se ne instalira i ne slusa na mrezi.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Autor: Danijel Zalac, danijelzalac.bgd@gmail.com, 2027. Sva prava zadrzana.
const verzija = "1.2.2"

//go:embed web
var web embed.FS

var (
	zeton  string
	adresa string
	gasi   = make(chan struct{})
	brava  sync.RWMutex // vracanje kopije zakljucava sve ostale zahteve
)

type instanca struct {
	Adresa string `json:"adresa"`
	Zeton  string `json:"zeton"`
}

func ugasi() {
	select {
	case gasi <- struct{}{}:
	default:
	}
}

func main() {
	bezProzora := flag.Bool("server", false, "pokreni bez prozora")
	port := flag.Int("port", 0, "port (0 = slobodan)")
	dir := flag.String("folder", "", "folder sa podacima (podrazumevano: folder programa)")
	flag.Parse()
	if *dir != "" {
		folder, _ = filepath.Abs(*dir)
	} else {
		e, err := os.Executable()
		if err != nil {
			prozorcic("Ne mogu da odredim folder programa: " + err.Error())
			return
		}
		folder = filepath.Dir(e)
	}
	if err := pokreni(*bezProzora, *port); err != nil {
		prozorcic(err.Error())
		os.Exit(1)
	}
}

func pokreni(bezProzora bool, port int) error {
	if err := os.MkdirAll(filepath.Join(folder, "podaci"), 0o700); err != nil {
		return fmt.Errorf("ne mogu da upišem u folder %s: %w", folder, err)
	}
	ifajl := filepath.Join(folder, "podaci", "instanca.json")
	// ako program vec radi nad ovim folderom, samo otvori jos jedan prozor
	if b, err := os.ReadFile(ifajl); err == nil {
		var i instanca
		if json.Unmarshal(b, &i) == nil && strings.HasPrefix(i.Adresa, "127.0.0.1:") {
			k := http.Client{Timeout: 2 * time.Second}
			if o, err := k.Get("http://" + i.Adresa + "/zdravo?t=" + i.Zeton); err == nil {
				t, _ := io.ReadAll(io.LimitReader(o.Body, 100))
				o.Body.Close()
				if string(t) == "eFaktura" {
					if !bezProzora {
						otvoriProzor("http://" + i.Adresa + "/?t=" + i.Zeton)
					}
					return nil
				}
			}
		}
	}
	lf, err := os.OpenFile(filepath.Join(folder, "podaci", "efaktura.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		log.SetOutput(lf)
		defer lf.Close()
	}
	if err := otvoriBazu(); err != nil {
		return fmt.Errorf("baza ne može da se otvori (%s): %w", dbPutan(), err)
	}
	defer func() { db.Close() }()
	if err := dnevnaKopija(); err != nil {
		log.Println("dnevna kopija:", err)
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("lokalni server ne može da se pokrene: %w", err)
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	zeton, adresa = hex.EncodeToString(b), l.Addr().String()
	js, _ := json.Marshal(instanca{adresa, zeton})
	if err := os.WriteFile(ifajl, js, 0o600); err != nil {
		return err
	}
	defer os.Remove(ifajl)
	s := &http.Server{Handler: ruter(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := s.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Println("server:", err)
			ugasi()
		}
	}()
	url := "http://" + adresa + "/?t=" + zeton
	if bezProzora {
		fmt.Println(url)
	} else {
		go func() {
			poc := time.Now()
			if otvoriProzor(url) && time.Since(poc) > 5*time.Second {
				ugasi() // prozor je zatvoren
			}
			// inace je otvoren obican pregledac: program se gasi dugmetom "Ugasi program"
		}()
	}
	// kopija na Google Drive: pri pokretanju, na 10 minuta i pri gasenju, samo ako ima promena
	kraj := make(chan struct{})
	go func() {
		for {
			if _, err := kopijaNaDrive(false, true); err != nil {
				log.Println(err)
			}
			// ako program ostane otvoren preko noci, i taj dan dobija lokalnu kopiju
			brava.RLock()
			if err := dnevnaKopija(); err != nil {
				log.Println("dnevna kopija:", err)
			}
			brava.RUnlock()
			select {
			case <-kraj:
				return
			case <-time.After(driveRazmak):
			}
		}
	}()
	<-gasi
	time.Sleep(200 * time.Millisecond)
	err = s.Close()
	close(kraj)
	gotovo := make(chan struct{})
	go func() {
		if _, e := kopijaNaDrive(false, true); e != nil {
			log.Println(e)
		}
		close(gotovo)
	}()
	select {
	case <-gotovo:
	case <-time.After(20 * time.Second):
		log.Println("kopija na Drive pri gasenju traje predugo, nastavlja se pri sledecem pokretanju")
	}
	return err
}

func ruter() http.Handler {
	m := http.NewServeMux()
	st, _ := fs.Sub(web, "web")
	m.Handle("GET /", http.FileServerFS(st))
	// tema se upisuje u stranicu pre prikaza, da tamna tema ne bljesne belo
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := fs.ReadFile(st, "index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := postavka(db, "tema")
		if !teme[t] {
			t = "zelena"
		}
		_, _ = w.Write([]byte(strings.Replace(string(b), "TEMA", t, 1)))
	})

	// api: vrati JSON ili gresku
	api := func(put string, f func(*http.Request) (any, error)) {
		m.HandleFunc(put, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
			o, err := f(r)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err != nil {
				var p poruka
				var so sefOdbio
				if errors.As(err, &p) || errors.As(err, &so) {
					w.WriteHeader(400)
				} else {
					log.Println(r.Method, r.URL.Path, err)
					w.WriteHeader(500)
				}
				_ = json.NewEncoder(w).Encode(red{"greska": err.Error()})
				return
			}
			if o == nil {
				o = red{"ok": true}
			}
			_ = json.NewEncoder(w).Encode(o)
		})
	}
	id := func(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }
	telo := func(r *http.Request, v any) error {
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			return greska("Podaci nisu ispravni: %v", err)
		}
		return nil
	}
	tx := func(f func(*sql.Tx) error) error { return transakcija(f) }

	api("GET /api/pocetak", func(r *http.Request) (any, error) {
		k, err := redovi(db, "SELECT * FROM konta ORDER BY konto")
		if err != nil {
			return nil, err
		}
		gg, err := redovi(db, "SELECT DISTINCT god FROM dokumenti ORDER BY god DESC")
		okr := okruzenje(db)
		return red{"verzija": verzija, "drive_folder": postavka(db, "drive_folder"),
			"tema": postavka(db, "tema"), "izgled": izgledFakture(), "boja": bojaFakture(), "smtp_server": postavka(db, "smtp_server"), "smtp_port": postavka(db, "smtp_port"), "smtp_korisnik": postavka(db, "smtp_korisnik"),
			"smtp_od": postavka(db, "smtp_od"), "smtp_ima": postavka(db, "smtp_lozinka") != "", "firma": mojaFirma(db), "logo": postavka(db, "logo"), "minus": postavka(db, "minus") == "1", "pdv_obaveza": postavka(db, "pdv_obaveza"), "napomena": postavka(db, "napomena"),
			"sef_okr": okr, "kljuc_demo": postavka(db, "sef_kljuc_demo") != "", "kljuc_produkcija": postavka(db, "sef_kljuc_produkcija") != "", "konta": k, "godine": gg, "folder": folder, "danas": sada().Format("2006-01-02")}, err
	})
	api("GET /api/pregled", func(r *http.Request) (any, error) {
		dan := sada().Format("2006-01-02")
		mes := dan[:8] + "01"
		x := sqlOtvoreno
		o, err := jedan(db, `SELECT
			(SELECT COALESCE(SUM(CASE vrsta WHEN 'FAK' THEN osnovica ELSE -osnovica END),0) FROM dokumenti WHERE vrsta IN('FAK','KO') AND status='proknjizen' AND datum>=?) promet,
			(SELECT COUNT(*) FROM dokumenti WHERE vrsta='FAK' AND status='proknjizen' AND datum>=?) faktura,
			(SELECT COALESCE(SUM(`+x+`),0) FROM dokumenti d WHERE vrsta='FAK' AND status='proknjizen') potrazivanja,
			(SELECT COALESCE(SUM(`+x+`),0) FROM dokumenti d WHERE vrsta='FAK' AND status='proknjizen' AND rok<?) kasni,
			(SELECT COALESCE(SUM(`+x+`),0) FROM dokumenti d WHERE vrsta='UFK' AND status='proknjizen') obaveze`, mes, mes, dan)
		if err != nil {
			return nil, err
		}
		if o["nacrti"], err = redovi(db, `SELECT d.id,d.vrsta,d.broj,d.datum,d.ukupno,COALESCE(p.naziv,'') partner FROM dokumenti d LEFT JOIN partneri p ON p.id=d.partner_id WHERE d.status='nacrt' ORDER BY d.id DESC LIMIT 12`); err != nil {
			return nil, err
		}
		if o["zasef"], err = redovi(db, `SELECT d.id,d.vrsta,d.broj,d.datum,d.ukupno,p.naziv partner FROM dokumenti d JOIN partneri p ON p.id=d.partner_id WHERE d.vrsta IN('FAK','KO','AVR') AND d.status='proknjizen' AND d.sef_id=0 AND length(p.pib)=9 ORDER BY d.datum LIMIT 12`); err != nil {
			return nil, err
		}
		ot, err := napraviIzvestaj("otvorene", nil)
		if err != nil {
			return nil, err
		}
		ka := []red{}
		for _, r := range ot.Redovi {
			if r["smer"] == "Potraživanje" && r["kasni"] != nil && len(ka) < 12 {
				ka = append(ka, r)
			}
		}
		o["kasne"] = ka
		return o, nil
	})
	api("POST /api/postavke", func(r *http.Request) (any, error) {
		var p struct {
			Firma                                                   *firma
			Logo, Obaveza, Napomena, Okr                            *string
			Minus                                                   *bool
			KljucDemo, KljucProdukcija                              *string
			Drive                                                   *string
			Tema, Izgled, Boja                                      *string
			SmtpServer, SmtpPort, SmtpKorisnik, SmtpOd, SmtpLozinka *string
		}
		if err := telo(r, &p); err != nil {
			return nil, err
		}
		return nil, tx(func(t *sql.Tx) error {
			if p.Firma != nil {
				f := p.Firma
				f.PIB, f.MB = strings.TrimSpace(f.PIB), strings.TrimSpace(f.MB)
				if strings.TrimSpace(f.Naziv) == "" {
					return greska("Upiši naziv firme.")
				}
				if !pibOK(f.PIB) {
					return greska("PIB nije ispravan (kontrolna cifra se ne slaže).")
				}
				if len(f.MB) != 8 || cifre(f.MB) != f.MB {
					return greska("Matični broj mora imati 8 cifara.")
				}
				if f.Racun != "" && racun18(f.Racun) == "" {
					return greska("Tekući račun nije ispravan. Format je 160-0000000123456-78, sa tačnim kontrolnim brojem.")
				}
				b, _ := json.Marshal(f)
				if err := upisiPostavku(t, "firma", string(b)); err != nil {
					return err
				}
			}
			if p.Logo != nil {
				if *p.Logo != "" && !strings.HasPrefix(*p.Logo, "data:image/png;base64,") && !strings.HasPrefix(*p.Logo, "data:image/jpeg;base64,") {
					return greska("Logo mora biti PNG ili JPG.")
				}
				if len(*p.Logo) > 1500000 {
					return greska("Logo je prevelik (najviše 1 MB).")
				}
			}
			if p.Drive != nil {
				*p.Drive = strings.TrimSpace(*p.Drive)
				if err := proveriDriveFolder(*p.Drive); err != nil {
					return err
				}
			}
			if p.Tema != nil && !teme[*p.Tema] {
				return greska("Nepoznata tema.")
			}
			if p.Izgled != nil && !izgledi[*p.Izgled] {
				return greska("Nepoznat izgled fakture.")
			}
			if p.Boja != nil && !bojaOK.MatchString(*p.Boja) {
				return greska("Boja nije ispravna.")
			}
			if p.SmtpPort != nil {
				if n, err := strconv.Atoi(*p.SmtpPort); err != nil || n < 1 || n > 65535 {
					return greska("Port nije ispravan.")
				}
			}
			if p.Okr != nil && sefAdrese[*p.Okr] == "" {
				return greska("Nepoznato SEF okruženje.")
			}
			if p.Obaveza != nil && *p.Obaveza != "35" && *p.Obaveza != "3" && *p.Obaveza != "432" {
				return greska("Nepoznat način nastanka PDV obaveze.")
			}
			for k, v := range map[string]*string{"logo": p.Logo, "pdv_obaveza": p.Obaveza, "napomena": p.Napomena, "sef_okr": p.Okr, "drive_folder": p.Drive, "tema": p.Tema, "izgled": p.Izgled, "boja": p.Boja, "smtp_server": p.SmtpServer, "smtp_port": p.SmtpPort, "smtp_korisnik": p.SmtpKorisnik, "smtp_od": p.SmtpOd} {
				if v != nil {
					if err := upisiPostavku(t, k, *v); err != nil {
						return err
					}
				}
			}
			if p.Minus != nil {
				v := "0"
				if *p.Minus {
					v = "1"
				}
				if err := upisiPostavku(t, "minus", v); err != nil {
					return err
				}
			}
			for k, v := range map[string]*string{"sef_kljuc_demo": p.KljucDemo, "sef_kljuc_produkcija": p.KljucProdukcija, "smtp_lozinka": p.SmtpLozinka} {
				if v != nil {
					z, err := zakljucaj(strings.TrimSpace(*v))
					if err != nil {
						return err
					}
					if err := upisiPostavku(t, k, z); err != nil {
						return err
					}
				}
			}
			return nil
		})
	})

	// ---- partneri i artikli ----
	api("GET /api/partneri", func(r *http.Request) (any, error) {
		return redovi(db, `SELECT p.*,(SELECT COALESCE(SUM(dug-pot),0) FROM knjizenja k WHERE k.partner_id=p.id) saldo FROM partneri p WHERE aktivan=1 ORDER BY naziv COLLATE NOCASE`)
	})
	api("POST /api/partneri", func(r *http.Request) (any, error) {
		var p struct {
			firma
			ID  int64 `json:"id"`
			Rok int64 `json:"rok"`
		}
		if err := telo(r, &p); err != nil {
			return nil, err
		}
		p.PIB, p.MB, p.Naziv, p.JBKJS = strings.TrimSpace(p.PIB), strings.TrimSpace(p.MB), strings.TrimSpace(p.Naziv), strings.TrimSpace(p.JBKJS)
		if p.Naziv == "" {
			return nil, greska("Upiši naziv partnera.")
		}
		if p.PIB != "" && !pibOK(p.PIB) && !(len(p.PIB) == 13 && cifre(p.PIB) == p.PIB) {
			return nil, greska("PIB nije ispravan (kontrolna cifra se ne slaže).")
		}
		if p.MB != "" && ((len(p.MB) != 8 && len(p.MB) != 13) || cifre(p.MB) != p.MB) {
			return nil, greska("Matični broj mora imati 8 cifara (ili 13 za JMBG).")
		}
		if p.JBKJS != "" && (len(p.JBKJS) != 5 || cifre(p.JBKJS) != p.JBKJS) {
			return nil, greska("JBKJS mora imati 5 cifara.")
		}
		if p.Racun != "" && racun18(p.Racun) == "" {
			return nil, greska("Tekući račun partnera nije ispravan.")
		}
		if p.Rok < 0 || p.Rok > 365 {
			return nil, greska("Rok plaćanja mora biti od 0 do 365 dana.")
		}
		if n, err := broj(db, "SELECT COUNT(*) FROM partneri WHERE pib=? AND pib<>'' AND id<>? AND aktivan=1", p.PIB, p.ID); err != nil || n > 0 {
			return nil, greska("Partner sa ovim PIB-om već postoji.")
		}
		a := []any{p.Naziv, p.PIB, p.MB, p.JBKJS, p.Adresa, p.PTT, p.Mesto, p.Email, p.Telefon, p.Racun, p.PDV, p.Rok}
		if p.ID == 0 {
			o, err := db.Exec("INSERT INTO partneri(naziv,pib,mb,jbkjs,adresa,ptt,mesto,email,telefon,racun,pdv,rok) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", a...)
			if err != nil {
				return nil, err
			}
			p.ID, _ = o.LastInsertId()
		} else if _, err := db.Exec("UPDATE partneri SET naziv=?,pib=?,mb=?,jbkjs=?,adresa=?,ptt=?,mesto=?,email=?,telefon=?,racun=?,pdv=?,rok=? WHERE id=?", append(a, p.ID)...); err != nil {
			return nil, err
		}
		return red{"id": p.ID}, nil
	})
	api("DELETE /api/partneri/{id}", func(r *http.Request) (any, error) {
		if _, err := db.Exec("DELETE FROM partneri WHERE id=?", id(r)); err == nil {
			return nil, nil
		} // koristi se u dokumentima: samo ga sakrij
		_, err := db.Exec("UPDATE partneri SET aktivan=0 WHERE id=?", id(r))
		return nil, err
	})
	api("GET /api/artikli", func(r *http.Request) (any, error) {
		return redovi(db, `SELECT a.*,(SELECT COALESCE(SUM(kol),0) FROM kretanja k WHERE k.artikal_id=a.id) stanje FROM artikli a WHERE aktivan=1 ORDER BY naziv COLLATE NOCASE`)
	})
	api("POST /api/artikli", func(r *http.Request) (any, error) {
		var a struct {
			ID                                    int64
			Sifra, Naziv, JM, Barkod, Kat, Razlog string
			Cena, Minimum                         int64
			Roba                                  bool
		}
		if err := telo(r, &a); err != nil {
			return nil, err
		}
		a.Naziv, a.Sifra = strings.TrimSpace(a.Naziv), strings.TrimSpace(a.Sifra)
		if a.Naziv == "" {
			return nil, greska("Upiši naziv artikla.")
		}
		if _, ok := kategorije[a.Kat]; !ok {
			return nil, greska("Izaberi poresku kategoriju.")
		}
		if a.Cena < 0 || a.Minimum < 0 {
			return nil, greska("Cena i minimum ne mogu biti negativni.")
		}
		if a.Sifra == "" {
			n, err := broj(db, "SELECT COALESCE(MAX(CAST(sifra AS INTEGER)),0)+1 FROM artikli WHERE sifra NOT GLOB '*[^0-9]*' AND length(sifra)<10")
			if err != nil {
				return nil, err
			}
			a.Sifra = fmt.Sprintf("%04d", n)
		}
		if n, err := broj(db, "SELECT COUNT(*) FROM artikli WHERE sifra=? AND id<>?", a.Sifra, a.ID); err != nil || n > 0 {
			return nil, greska("Šifra %s je već iskorišćena.", a.Sifra)
		}
		if a.ID != 0 && !a.Roba {
			if n, err := broj(db, "SELECT COUNT(*) FROM kretanja WHERE artikal_id=?", a.ID); err != nil || n > 0 {
				return nil, greska("Artikal ima promet na zalihi, pa mora ostati roba.")
			}
		}
		if a.JM == "" {
			a.JM = "kom"
		}
		v := []any{a.Sifra, a.Naziv, a.JM, a.Barkod, a.Cena, a.Kat, a.Razlog, a.Roba, a.Minimum}
		if a.ID == 0 {
			o, err := db.Exec("INSERT INTO artikli(sifra,naziv,jm,barkod,cena,kat,razlog,roba,minimum) VALUES(?,?,?,?,?,?,?,?,?)", v...)
			if err != nil {
				return nil, err
			}
			a.ID, _ = o.LastInsertId()
		} else if _, err := db.Exec("UPDATE artikli SET sifra=?,naziv=?,jm=?,barkod=?,cena=?,kat=?,razlog=?,roba=?,minimum=? WHERE id=?", append(v, a.ID)...); err != nil {
			return nil, err
		}
		return red{"id": a.ID}, nil
	})
	api("DELETE /api/artikli/{id}", func(r *http.Request) (any, error) {
		if k, _, err := stanjeArtikla(db, id(r)); err != nil || k != 0 {
			return nil, greska("Artikal ima stanje na zalihi i ne može da se obriše.")
		}
		if _, err := db.Exec("DELETE FROM artikli WHERE id=?", id(r)); err == nil {
			return nil, nil
		}
		_, err := db.Exec("UPDATE artikli SET aktivan=0 WHERE id=?", id(r))
		return nil, err
	})

	// ---- dokumenti ----
	api("GET /api/dok", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		return redovi(db, `SELECT d.id,d.vrsta,d.broj,d.datum,d.rok,d.status,d.osnovica,d.pdv,d.ukupno,d.sef_id,d.sef_status,COALESCE(p.naziv,'') partner,
			CASE WHEN d.status='proknjizen' AND d.vrsta IN('FAK','AVR','UFK') THEN `+sqlOtvoreno+` END otvoreno
			FROM dokumenti d LEFT JOIN partneri p ON p.id=d.partner_id WHERE d.vrsta=? AND (?='' OR d.god=?) ORDER BY d.status='nacrt' DESC,d.datum DESC,d.redni DESC,d.id DESC`, q.Get("vrsta"), q.Get("god"), q.Get("god"))
	})
	api("GET /api/dok/{id}", func(r *http.Request) (any, error) {
		d, err := ucitajDok(db, id(r))
		if err != nil {
			return nil, err
		}
		v, err := redovi(db, "SELECT id,vrsta,broj,status,datum,ukupno FROM dokumenti WHERE ref_id=? ORDER BY id", d.ID)
		if err != nil {
			return nil, err
		}
		u, err := redovi(db, "SELECT * FROM uplate WHERE dok_id=? ORDER BY datum,id", d.ID)
		if err != nil {
			return nil, err
		}
		p, err := redovi(db, "SELECT vreme,adresa FROM poslato WHERE dok_id=? ORDER BY id", d.ID)
		return red{"dok": d, "veze": v, "uplate": u, "poslato": p}, err
	})
	api("POST /api/racunaj", func(r *http.Request) (any, error) {
		var d dokument
		if err := telo(r, &d); err != nil {
			return nil, err
		}
		for _, s := range d.Stavke {
			if puta(s.Kol, s.Cena).BitLen() > 80 {
				return nil, greska("Iznos je prevelik.")
			}
		}
		return saberi(d.Stavke, d.Pdv20Fix, d.Pdv10Fix), nil
	})
	api("POST /api/dok", func(r *http.Request) (any, error) {
		var d dokument
		if err := telo(r, &d); err != nil {
			return nil, err
		}
		err := tx(func(t *sql.Tx) error { return sacuvajDok(t, &d) })
		return red{"id": d.ID}, err
	})
	api("DELETE /api/dok/{id}", func(r *http.Request) (any, error) {
		return nil, tx(func(t *sql.Tx) error {
			d, err := ucitajDok(t, id(r))
			if err != nil {
				return err
			}
			if d.Status != "nacrt" {
				return greska("Proknjižen dokument ne može da se briše, samo da se stornira.")
			}
			if _, err := t.Exec("UPDATE dokumenti SET ref_id=NULL WHERE ref_id=? AND status='nacrt'", d.ID); err != nil {
				return err
			}
			_, err = t.Exec("DELETE FROM dokumenti WHERE id=?", d.ID)
			return err
		})
	})
	api("POST /api/dok/{id}/knjizi", func(r *http.Request) (any, error) {
		return nil, tx(func(t *sql.Tx) error { return proknjizi(t, id(r)) })
	})
	api("POST /api/dok/{id}/kopiraj", func(r *http.Request) (any, error) {
		var n int64
		err := tx(func(t *sql.Tx) (e error) { n, e = kopiraj(t, id(r), r.URL.Query().Get("u")); return })
		return red{"id": n}, err
	})
	api("POST /api/dok/{id}/storno", func(r *http.Request) (any, error) {
		var p struct{ Datum, Komentar string }
		if err := telo(r, &p); err != nil {
			return nil, err
		}
		d, err := ucitajDok(db, id(r))
		if err != nil {
			return nil, err
		}
		if !ulazni(d) && d.SefStatus == "Nepotvrđeno" {
			return nil, greska("Slanje na SEF nije potvrđeno. Prvo ga ponovi, pa onda storniraj.")
		}
		if !ulazni(d) && d.SefID != 0 {
			if strings.TrimSpace(p.Komentar) == "" {
				return nil, greska("Dokument je na SEF-u, pa je razlog storna obavezan.")
			}
			// prvo proba bez upisa, da se ne stornira na SEF-u ono sto ovde ne moze
			e := tx(func(t *sql.Tx) error {
				if err := storniraj(t, d.ID, p.Datum); err != nil {
					return err
				}
				return errProba
			})
			if !errors.Is(e, errProba) {
				return nil, e
			}
			if err := stornoSEF(r.Context(), d, p.Komentar); err != nil {
				return nil, err
			}
		}
		return nil, tx(func(t *sql.Tx) error { return storniraj(t, d.ID, p.Datum) })
	})
	m.HandleFunc("GET /api/dok/{id}/xml", func(w http.ResponseWriter, r *http.Request) {
		d, err := ucitajDok(db, id(r))
		var b []byte
		if err == nil {
			if x := ""; d.ImaXML {
				err = db.QueryRow("SELECT xml FROM dokumenti WHERE id=?", d.ID).Scan(&x)
				b = []byte(x)
			} else {
				b, err = napraviUBL(db, d)
			}
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(red{"greska": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write(b)
	})
	m.HandleFunc("GET /stampa/{id}", func(w http.ResponseWriter, r *http.Request) { stampa(w, r, id(r)) })
	m.HandleFunc("GET /api/dok/{id}/pdf", func(w http.ResponseWriter, r *http.Request) {
		b, err := pdfDokumenta(r.Context(), id(r))
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(red{"greska": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(b)
	})
	api("POST /api/dok/{id}/mejl", func(r *http.Request) (any, error) {
		var p pismo
		if err := telo(r, &p); err != nil {
			return nil, err
		}
		return nil, posaljiDokument(r.Context(), id(r), p)
	})
	api("POST /api/mejlproba", func(r *http.Request) (any, error) {
		a := postavka(db, "smtp_od")
		if a == "" {
			a = postavka(db, "smtp_korisnik")
		}
		return red{"adresa": a}, posalji(r.Context(), pismo{Za: a, Naslov: "eFaktura: proba pošte", Tekst: "Slanje pošte iz programa eFaktura radi."}, "", nil)
	})
	api("GET /api/nbs", func(r *http.Request) (any, error) {
		return nbsFirma(r.Context(), strings.TrimSpace(r.URL.Query().Get("pib")))
	})
	api("GET /api/avansi", func(r *http.Request) (any, error) {
		p, _ := strconv.ParseInt(r.URL.Query().Get("partner"), 10, 64)
		f, _ := strconv.ParseInt(r.URL.Query().Get("faktura"), 10, 64)
		return slobodniAvansi(db, p, f)
	})
	api("POST /api/izvod", func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, greska("Fajl je prevelik.")
		}
		l, err := procitajIzvod(b)
		if err != nil {
			return nil, err
		}
		for i := range l {
			if err := predlozi(db, &l[i]); err != nil {
				return nil, err
			}
		}
		d, err := otvoreniDok(db)
		ot := []red{}
		for _, x := range d {
			if x.vrsta != "PON" {
				ot = append(ot, red{"id": x.id, "vrsta": x.vrsta, "broj": x.broj, "partner_id": x.partner, "otv": x.otv})
			}
		}
		return red{"izvodi": l, "otvoreni": ot, "racun": racun18(mojaFirma(db).Racun)}, err
	})
	api("POST /api/izvod/knjizi", func(r *http.Request) (any, error) {
		var s []uplata
		if err := telo(r, &s); err != nil {
			return nil, err
		}
		n := 0
		err := tx(func(t *sql.Tx) (e error) { n, e = knjiziIzvod(t, s); return })
		return red{"broj": n}, err
	})

	// ---- SEF ----
	api("POST /api/sef/proba", func(r *http.Request) (any, error) {
		_, err := sefPoziv(r.Context(), okruzenje(db), "GET", "sales-invoice/getValueAddedTaxExemptionReasonList", nil, nil, "")
		return nil, err
	})
	api("POST /api/sef/preuzmi", func(r *http.Request) (any, error) {
		return preuzmiSEF(r.Context(), r.URL.Query().Get("od"), r.URL.Query().Get("do"))
	})
	api("POST /api/dok/{id}/sef", func(r *http.Request) (any, error) {
		return nil, posaljiSEF(r.Context(), id(r), r.URL.Query().Get("cir") == "1")
	})
	api("POST /api/dok/{id}/sefstatus", func(r *http.Request) (any, error) {
		s, err := osveziSEF(r.Context(), id(r))
		return red{"status": s}, err
	})
	api("POST /api/dok/{id}/odgovor", func(r *http.Request) (any, error) {
		var p struct {
			Prihvati bool
			Komentar string
		}
		if err := telo(r, &p); err != nil {
			return nil, err
		}
		return nil, odgovorSEF(r.Context(), id(r), p.Prihvati, p.Komentar)
	})
	api("POST /api/uvoz", func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, greska("Fajl je prevelik.")
		}
		var n int64
		err = tx(func(t *sql.Tx) (e error) { n, e = uvezi(t, b, 0, "", ""); return })
		return red{"id": n}, err
	})

	// ---- novac i finansijsko ----
	api("GET /api/uplate", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		return redovi(db, `SELECT u.*,COALESCE(p.naziv,'') partner,COALESCE(d.broj,'') dok FROM uplate u LEFT JOIN partneri p ON p.id=u.partner_id LEFT JOIN dokumenti d ON d.id=u.dok_id WHERE u.datum BETWEEN ? AND ? ORDER BY u.datum DESC,u.id DESC`, q.Get("od"), q.Get("do"))
	})
	api("POST /api/uplate", func(r *http.Request) (any, error) {
		var u uplata
		if err := telo(r, &u); err != nil {
			return nil, err
		}
		return nil, tx(func(t *sql.Tx) error { return upisiUplatu(t, &u) })
	})
	api("DELETE /api/uplate/{id}", func(r *http.Request) (any, error) {
		return nil, tx(func(t *sql.Tx) error { return obrisiUplatu(t, id(r)) })
	})
	api("POST /api/konta", func(r *http.Request) (any, error) {
		var k struct{ Konto, Naziv string }
		if err := telo(r, &k); err != nil {
			return nil, err
		}
		if len(k.Konto) < 3 || len(k.Konto) > 10 || cifre(k.Konto) != k.Konto || strings.TrimSpace(k.Naziv) == "" {
			return nil, greska("Konto ima 3 do 10 cifara i mora imati naziv.")
		}
		_, err := db.Exec("INSERT INTO konta VALUES(?,?) ON CONFLICT(konto) DO UPDATE SET naziv=excluded.naziv", k.Konto, strings.TrimSpace(k.Naziv))
		return nil, err
	})
	api("POST /api/nalog", func(r *http.Request) (any, error) {
		var n struct {
			Datum, Opis string
			Stavke      []stavNaloga
		}
		if err := telo(r, &n); err != nil {
			return nil, err
		}
		if !datumOK(n.Datum) || strings.TrimSpace(n.Opis) == "" {
			return nil, greska("Upiši datum i opis naloga.")
		}
		return nil, tx(func(t *sql.Tx) error {
			i, err := upisiNalog(t, n.Datum, n.Opis, nil, nil, n.Stavke)
			if err == nil && i == 0 {
				return greska("Nalog nema iznosa.")
			}
			return err
		})
	})
	api("DELETE /api/nalog/{id}", func(r *http.Request) (any, error) {
		o, err := db.Exec("DELETE FROM nalozi WHERE id=? AND dok_id IS NULL AND uplata_id IS NULL", id(r))
		if err != nil {
			return nil, err
		}
		if n, _ := o.RowsAffected(); n == 0 {
			return nil, greska("Automatski nalog se ne briše ručno. Storniraj dokument ili obriši uplatu.")
		}
		return nil, nil
	})
	api("GET /api/izv/{ime}", func(r *http.Request) (any, error) { return napraviIzvestaj(r.PathValue("ime"), r.URL.Query()) })

	// ---- kopije i gasenje ----
	api("GET /api/kopije", func(r *http.Request) (any, error) { return spisakKopija(), nil })
	api("POST /api/kopije", func(r *http.Request) (any, error) {
		i, err := napraviKopiju("rucna-" + sada().Format("2006-01-02-150405") + ".db")
		return red{"ime": i}, err
	})
	api("POST /api/vrati", func(r *http.Request) (any, error) {
		// folder za Drive je podesavanje ovog racunara, pa ostaje i posle vracanja
		df := postavka(db, "drive_folder")
		vrati := vratiKopiju
		if r.URL.Query().Get("drive") == "1" {
			vrati = vratiSaDrive
		}
		if err := vrati(r.URL.Query().Get("ime")); err != nil {
			return nil, err
		}
		os.Remove(driveFajl())
		return nil, upisiPostavku(db, "drive_folder", df)
	})
	api("GET /api/drive", func(r *http.Request) (any, error) {
		s := citajDrive()
		return red{"folder": postavka(db, "drive_folder"), "vreme": s.Vreme, "greska": s.Greska}, nil
	})
	api("GET /api/drive/kopije", func(r *http.Request) (any, error) { return driveKopije(), nil })
	api("GET /api/drive/nadji", func(r *http.Request) (any, error) { return red{"folder": nadjiDrive()}, nil })
	api("POST /api/drive", func(r *http.Request) (any, error) {
		ok, err := kopijaNaDrive(true, false)
		return red{"napravljena": ok}, err
	})
	api("POST /api/ugasi", func(r *http.Request) (any, error) { ugasi(); return nil, nil })

	return zastita(m)
}

var errProba = errors.New("proba")

// zastita: samo nas prozor sme da pristupi. Proverava Host (DNS rebinding), zeton i zaglavlje za izmene (CSRF).
func zastita(h http.Handler) http.Handler {
	isti := func(a string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(zeton)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != adresa {
			http.Error(w, "Zabranjeno", 403)
			return
		}
		g := w.Header()
		g.Set("X-Content-Type-Options", "nosniff")
		g.Set("Cache-Control", "no-store")
		g.Set("Referrer-Policy", "no-referrer")
		g.Set("X-Frame-Options", "SAMEORIGIN")
		g.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; form-action 'none'")
		t := r.URL.Query().Get("t")
		if r.URL.Path == "/zdravo" && isti(t) {
			_, _ = w.Write([]byte("eFaktura"))
			return
		}
		if r.Method == "GET" && r.URL.Path == "/" && t != "" && isti(t) {
			http.SetCookie(w, &http.Cookie{Name: "ef", Value: zeton, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			// obicna stranica umesto 302, da Strict kolacic sigurno bude poslat
			g.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><meta http-equiv="refresh" content="0;url=/"><title>eFaktura</title>`))
			return
		}
		k, err := r.Cookie("ef")
		if err != nil || !isti(k.Value) {
			http.Error(w, "Pokreni program preko eFaktura.exe.", 403)
			return
		}
		if r.Method != "GET" && r.Header.Get("X-EF") != "1" {
			http.Error(w, "Zabranjeno", 403)
			return
		}
		if r.URL.Path == "/api/vrati" {
			brava.Lock()
			defer brava.Unlock()
		} else {
			brava.RLock()
			defer brava.RUnlock()
		}
		h.ServeHTTP(w, r)
	})
}
