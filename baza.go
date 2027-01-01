package main

// baza.go - SQLite baza, pomocne funkcije, rezervne kopije.
//
// Iznosi se cuvaju kao celi brojevi da ne bi bilo gresaka u zaokruzivanju:
//   novac    -> pare            (1 RSD  = 100)
//   kolicina -> hiljaditi deo   (1 kom  = 1000)
//   cena     -> desethiljaditi  (1 RSD  = 10000)
//   rabat    -> stoti deo %     (10 %   = 1000)

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const sema = `
CREATE TABLE IF NOT EXISTS postavke(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS partneri(
  id INTEGER PRIMARY KEY, naziv TEXT NOT NULL, pib TEXT NOT NULL DEFAULT '', mb TEXT NOT NULL DEFAULT '',
  jbkjs TEXT NOT NULL DEFAULT '', adresa TEXT NOT NULL DEFAULT '', ptt TEXT NOT NULL DEFAULT '', mesto TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '', telefon TEXT NOT NULL DEFAULT '', racun TEXT NOT NULL DEFAULT '',
  pdv INTEGER NOT NULL DEFAULT 1, rok INTEGER NOT NULL DEFAULT 15, aktivan INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS artikli(
  id INTEGER PRIMARY KEY, sifra TEXT NOT NULL UNIQUE, naziv TEXT NOT NULL, jm TEXT NOT NULL DEFAULT 'kom', barkod TEXT NOT NULL DEFAULT '',
  cena INTEGER NOT NULL DEFAULT 0, kat TEXT NOT NULL DEFAULT 'S20', razlog TEXT NOT NULL DEFAULT '',
  roba INTEGER NOT NULL DEFAULT 0, minimum INTEGER NOT NULL DEFAULT 0, aktivan INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS dokumenti(
  id INTEGER PRIMARY KEY, vrsta TEXT NOT NULL, broj TEXT NOT NULL DEFAULT '', redni INTEGER NOT NULL DEFAULT 0, god INTEGER NOT NULL,
  datum TEXT NOT NULL, promet TEXT NOT NULL, rok TEXT NOT NULL, partner_id INTEGER REFERENCES partneri(id),
  status TEXT NOT NULL DEFAULT 'nacrt', napomena TEXT NOT NULL DEFAULT '', mesto TEXT NOT NULL DEFAULT '',
  ref_id INTEGER REFERENCES dokumenti(id), konto TEXT NOT NULL DEFAULT '', odbitak INTEGER NOT NULL DEFAULT 1, vraca INTEGER NOT NULL DEFAULT 1,
  porudzbina TEXT NOT NULL DEFAULT '', ugovor TEXT NOT NULL DEFAULT '',
  osnovica INTEGER NOT NULL DEFAULT 0, pdv INTEGER NOT NULL DEFAULT 0, ukupno INTEGER NOT NULL DEFAULT 0,
  pdv20_fix INTEGER, pdv10_fix INTEGER,
  storno_datum TEXT NOT NULL DEFAULT '', snimak TEXT NOT NULL DEFAULT '', poziv TEXT NOT NULL DEFAULT '',
  sef_id INTEGER NOT NULL DEFAULT 0, sef_status TEXT NOT NULL DEFAULT '', sef_zahtev TEXT NOT NULL DEFAULT '', sef_okr TEXT NOT NULL DEFAULT '', xml TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS ix_dok ON dokumenti(vrsta,datum);
CREATE TABLE IF NOT EXISTS stavke(
  id INTEGER PRIMARY KEY, dok_id INTEGER NOT NULL REFERENCES dokumenti(id) ON DELETE CASCADE, rb INTEGER NOT NULL,
  artikal_id INTEGER REFERENCES artikli(id), naziv TEXT NOT NULL, jm TEXT NOT NULL, kol INTEGER NOT NULL, cena INTEGER NOT NULL,
  rabat INTEGER NOT NULL DEFAULT 0, kat TEXT NOT NULL, razlog TEXT NOT NULL DEFAULT '', osnovica INTEGER NOT NULL, fiks INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_st ON stavke(dok_id);
CREATE TABLE IF NOT EXISTS kretanja(
  id INTEGER PRIMARY KEY, datum TEXT NOT NULL, artikal_id INTEGER NOT NULL REFERENCES artikli(id), dok_id INTEGER NOT NULL REFERENCES dokumenti(id),
  kol INTEGER NOT NULL, vrednost INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_kr ON kretanja(artikal_id);
CREATE TABLE IF NOT EXISTS uplate(
  id INTEGER PRIMARY KEY, datum TEXT NOT NULL, smer TEXT NOT NULL, nacin TEXT NOT NULL, partner_id INTEGER REFERENCES partneri(id),
  dok_id INTEGER REFERENCES dokumenti(id), iznos INTEGER NOT NULL, konto TEXT NOT NULL DEFAULT '', opis TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS konta(konto TEXT PRIMARY KEY, naziv TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS nalozi(
  id INTEGER PRIMARY KEY, god INTEGER NOT NULL, broj INTEGER NOT NULL, datum TEXT NOT NULL, opis TEXT NOT NULL,
  dok_id INTEGER REFERENCES dokumenti(id), uplata_id INTEGER REFERENCES uplate(id), UNIQUE(god,broj));
CREATE TABLE IF NOT EXISTS knjizenja(
  id INTEGER PRIMARY KEY, nalog_id INTEGER NOT NULL REFERENCES nalozi(id) ON DELETE CASCADE, konto TEXT NOT NULL REFERENCES konta(konto),
  partner_id INTEGER REFERENCES partneri(id), dug INTEGER NOT NULL DEFAULT 0, pot INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_kn ON knjizenja(konto);
CREATE TABLE IF NOT EXISTS avansi(
  faktura_id INTEGER NOT NULL REFERENCES dokumenti(id) ON DELETE CASCADE, avans_id INTEGER NOT NULL REFERENCES dokumenti(id),
  iznos INTEGER NOT NULL, grupe TEXT NOT NULL DEFAULT '[]', PRIMARY KEY(faktura_id,avans_id));
CREATE TABLE IF NOT EXISTS poslato(
  id INTEGER PRIMARY KEY, dok_id INTEGER NOT NULL REFERENCES dokumenti(id) ON DELETE CASCADE, vreme TEXT NOT NULL, adresa TEXT NOT NULL, naslov TEXT NOT NULL);
`

// kolone dodate posle verzije 1.1; postojecoj bazi se dodaju pri otvaranju
var noveKolone = [][3]string{
	{"dokumenti", "avans", "INTEGER NOT NULL DEFAULT 0"},
	{"uplate", "izvod", "TEXT NOT NULL DEFAULT ''"},
}

var pocetnaKonta = [][2]string{
	{"0200", "Zemljište"}, {"0220", "Građevinski objekti"}, {"0230", "Postrojenja i oprema"}, {"0290", "Ispravka vrednosti osnovnih sredstava"},
	{"1010", "Materijal"}, {"1320", "Roba u prometu na veliko"}, {"1340", "Roba u prometu na malo"}, {"1500", "Plaćeni avansi za zalihe i usluge"},
	{"2040", "Kupci u zemlji"}, {"2410", "Tekući (poslovni) računi"}, {"2430", "Blagajna"},
	{"2700", "PDV u primljenim fakturama po opštoj stopi"}, {"2710", "PDV u primljenim fakturama po posebnoj stopi"},
	{"3000", "Osnovni kapital"}, {"3400", "Neraspoređeni dobitak ranijih godina"}, {"3500", "Gubitak ranijih godina"},
	{"4220", "Kratkoročni krediti u zemlji"}, {"4300", "Primljeni avansi"}, {"4350", "Dobavljači u zemlji"},
	{"4500", "Obaveze za neto zarade"}, {"4510", "Obaveze za porez na zarade"}, {"4520", "Obaveze za doprinose na teret zaposlenog"}, {"4530", "Obaveze za doprinose na teret poslodavca"},
	{"4700", "PDV po izdatim fakturama po opštoj stopi"}, {"4710", "PDV po izdatim fakturama po posebnoj stopi"}, {"4720", "PDV po primljenim avansima po opštoj stopi"}, {"4730", "PDV po primljenim avansima po posebnoj stopi"}, {"4790", "Obaveze za PDV po osnovu razlike"},
	{"4820", "Obaveze za poreze i druge dažbine"},
	{"5010", "Nabavna vrednost prodate robe"}, {"5120", "Troškovi ostalog materijala"}, {"5130", "Troškovi goriva i energije"},
	{"5200", "Troškovi zarada (bruto)"}, {"5210", "Troškovi doprinosa na teret poslodavca"}, {"5310", "Troškovi transportnih usluga"}, {"5320", "Troškovi usluga održavanja"},
	{"5330", "Troškovi zakupnina"}, {"5350", "Troškovi reklame i propagande"}, {"5390", "Troškovi ostalih usluga"}, {"5400", "Troškovi amortizacije"},
	{"5500", "Troškovi neproizvodnih usluga"}, {"5510", "Troškovi reprezentacije"}, {"5530", "Troškovi platnog prometa"}, {"5550", "Troškovi poreza"}, {"5590", "Ostali nematerijalni troškovi"},
	{"5620", "Rashodi kamata"}, {"5740", "Manjkovi"}, {"6040", "Prihodi od prodaje robe u zemlji"}, {"6140", "Prihodi od prodaje usluga u zemlji"},
	{"6620", "Prihodi od kamata"}, {"6740", "Viškovi"}, {"6790", "Ostali nepomenuti prihodi"},
}

type red = map[string]any

// upit je zajednicko za *sql.DB i *sql.Tx
type upit interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// greska koja se prikazuje korisniku
type poruka string

func (p poruka) Error() string { return string(p) }
func greska(f string, a ...any) error {
	return poruka(fmt.Sprintf(f, a...))
}

var (
	db      *sql.DB
	folder  string // folder u kome je program
	sada    = time.Now
	dbPutan = func() string { return filepath.Join(folder, "podaci", "efaktura.db") }
	kopije  = func() string { return filepath.Join(folder, "kopije") }
)

func otvoriBazu() error {
	if err := os.MkdirAll(filepath.Dir(dbPutan()), 0o700); err != nil {
		return err
	}
	d, err := sql.Open("sqlite", "file:"+strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(filepath.ToSlash(dbPutan()))+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)")
	if err != nil {
		return err
	}
	d.SetMaxOpenConns(1)
	if _, err = d.Exec(sema); err != nil {
		d.Close()
		return err
	}
	for _, k := range noveKolone {
		n, err := broj(d, "SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", k[0], k[1])
		if err == nil && n == 0 {
			_, err = d.Exec("ALTER TABLE " + k[0] + " ADD COLUMN " + k[1] + " " + k[2])
		}
		if err != nil {
			d.Close()
			return err
		}
	}
	for _, k := range pocetnaKonta {
		if _, err = d.Exec("INSERT OR IGNORE INTO konta VALUES(?,?)", k[0], k[1]); err != nil {
			d.Close()
			return err
		}
	}
	db = d
	return nil
}

// redovi ucitava ceo rezultat odjednom (baza ima jednu konekciju, pa se ne sme drzati otvoren upit)
func redovi(u upit, q string, a ...any) ([]red, error) {
	rs, err := u.Query(q, a...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	kol, _ := rs.Columns()
	out := []red{}
	for rs.Next() {
		v := make([]any, len(kol))
		p := make([]any, len(kol))
		for i := range v {
			p[i] = &v[i]
		}
		if err := rs.Scan(p...); err != nil {
			return nil, err
		}
		m := red{}
		for i, k := range kol {
			if b, ok := v[i].([]byte); ok {
				v[i] = string(b)
			}
			m[k] = v[i]
		}
		out = append(out, m)
	}
	return out, rs.Err()
}

func jedan(u upit, q string, a ...any) (red, error) {
	r, err := redovi(u, q, a...)
	if err != nil {
		return nil, err
	}
	if len(r) == 0 {
		return nil, greska("Podatak nije pronađen.")
	}
	return r[0], nil
}

func broj(u upit, q string, a ...any) (int64, error) {
	var n sql.NullInt64
	err := u.QueryRow(q, a...).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n.Int64, err
}

func transakcija(f func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func postavka(u upit, k string) string {
	var v string
	_ = u.QueryRow("SELECT v FROM postavke WHERE k=?", k).Scan(&v)
	return v
}
func upisiPostavku(u upit, k, v string) error {
	_, err := u.Exec("INSERT INTO postavke VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", k, v)
	return err
}

// ---- rezervne kopije ----

func napraviKopiju(ime string) (string, error) {
	if err := os.MkdirAll(kopije(), 0o700); err != nil {
		return "", err
	}
	p := filepath.Join(kopije(), ime)
	tmp := p + ".tmp"
	os.Remove(tmp)
	if _, err := db.Exec("VACUUM INTO ?", tmp); err != nil {
		return "", err
	}
	return ime, os.Rename(tmp, p)
}

// jedna automatska kopija dnevno, cuva se poslednjih 30 automatskih
func dnevnaKopija() error {
	ime := "auto-" + sada().Format("2006-01-02") + ".db"
	if _, err := os.Stat(filepath.Join(kopije(), ime)); err == nil {
		return nil
	}
	if _, err := napraviKopiju(ime); err != nil {
		return err
	}
	l, _ := filepath.Glob(filepath.Join(kopije(), "auto-*.db"))
	sort.Strings(l)
	for len(l) > 30 {
		os.Remove(l[0])
		l = l[1:]
	}
	return nil
}

func spisakKopija() []red {
	l, _ := filepath.Glob(filepath.Join(kopije(), "*.db"))
	out := []red{}
	for _, p := range l {
		if s, err := os.Stat(p); err == nil {
			out = append(out, red{"ime": filepath.Base(p), "vreme": s.ModTime().Format("2006-01-02 15:04"), "velicina": s.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["vreme"].(string) > out[j]["vreme"].(string) })
	return out
}

func vratiKopiju(ime string) error {
	if ime != filepath.Base(ime) || !strings.HasSuffix(ime, ".db") || strings.ContainsAny(ime, `/\:`) {
		return greska("Neispravno ime kopije.")
	}
	izv := filepath.Join(kopije(), ime)
	// provera da je kopija ispravna pre nego sto dira pravu bazu
	t, err := sql.Open("sqlite", "file:"+filepath.ToSlash(izv)+"?mode=ro")
	if err != nil {
		return err
	}
	var ok string
	err = t.QueryRow("PRAGMA integrity_check").Scan(&ok)
	if err == nil {
		_, err = t.Exec("SELECT 1 FROM dokumenti LIMIT 1")
	}
	t.Close()
	if err != nil || ok != "ok" {
		return greska("Kopija nije ispravna, baza nije menjana.")
	}
	sadrzaj, err := os.ReadFile(izv)
	if err != nil {
		return err
	}
	if _, err := napraviKopiju("pre-vracanja-" + sada().Format("2006-01-02-150405") + ".db"); err != nil {
		return err
	}
	novi := dbPutan() + ".novi"
	if err := os.WriteFile(novi, sadrzaj, 0o600); err != nil {
		return err
	}
	db.Close()
	err = os.Rename(novi, dbPutan())
	if e := otvoriBazu(); e != nil {
		return e
	}
	return err
}
