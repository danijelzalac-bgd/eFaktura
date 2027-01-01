package main

// drive.go - kopija na Google Drive (ili bilo koji drugi folder) na 10 minuta, samo ako je bilo promena.
//
// Program upisuje u folder koji sinhronizuje "Google Drive za racunar", pa ovde nema Google naloga ni lozinke.
// Redosled je bitan: nova kopija se upise i proveri, pa se tek onda brise stara.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const driveRazmak = 10 * time.Minute

type driveStanje struct {
	Brojac uint32 `json:"brojac"` // brojac izmena baze u trenutku poslednje uspesne kopije
	Vreme  string `json:"vreme"`
	Ime    string `json:"ime"`
	Greska string `json:"greska"`
}

var (
	driveBrava sync.Mutex
	driveIme   = regexp.MustCompile(`^eFaktura-\d{9}-[0-9a-f]{8}-\d{4}-\d{2}-\d{2}-\d{6}\.db$`)
)

func driveFajl() string { return filepath.Join(folder, "podaci", "drive.json") }
func citajDrive() driveStanje {
	var s driveStanje
	if b, err := os.ReadFile(driveFajl()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}
func pisiDrive(s driveStanje) {
	b, _ := json.Marshal(s)
	_ = os.WriteFile(driveFajl(), b, 0o600)
}

// brojacIzmena: SQLite u zaglavlju fajla (bajtovi 24-27) povecava broj pri svakom upisu
func brojacIzmena() (uint32, error) {
	f, err := os.Open(dbPutan())
	if err != nil {
		return 0, err
	}
	defer f.Close()
	b := make([]byte, 4)
	if _, err := f.ReadAt(b, 24); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b), nil
}

// proveriDriveFolder se zove kad korisnik bira folder
func proveriDriveFolder(p string) error {
	if p == "" {
		return nil
	}
	if !filepath.IsAbs(p) {
		return greska("Upiši punu putanju, npr. G:\\My Drive.")
	}
	if s, err := os.Stat(p); err != nil || !s.IsDir() {
		return greska("Folder %s ne postoji. Proveri da li je Google Drive za računar pokrenut.", p)
	}
	if r, err := filepath.Rel(folder, p); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return greska("Izaberi folder van foldera programa, inače to nije prava kopija.")
	}
	return nil
}

// bazaID razlikuje baze. Bez toga bi nova prazna baza iste firme obrisala dobru kopiju stare.
func bazaID() (string, error) {
	if x := postavka(db, "baza_id"); len(x) == 8 {
		return x, nil
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	x := hex.EncodeToString(b)
	return x, upisiPostavku(db, "baza_id", x)
}

// snimiLokalno pravi proverenu privremenu kopiju. Poziva se dok je brava zakljucana za citanje.
func snimiLokalno(obavezno bool) (tmp, cilj, ime string, br uint32, err error) {
	cilj = postavka(db, "drive_folder")
	f := mojaFirma(db)
	if cilj == "" || f.PIB == "" {
		return "", "", "", 0, nil
	}
	id, err := bazaID()
	if err != nil {
		return
	}
	// brojac pre kopije: ako se nesto upise tokom kopiranja, sledeci krug ce to uhvatiti
	if br, err = brojacIzmena(); err != nil {
		return
	}
	st := citajDrive()
	if !obavezno && st.Ime != "" && st.Brojac == br && st.Greska == "" {
		return "", "", "", 0, nil
	}
	tmp = filepath.Join(folder, "podaci", "drive.tmp")
	os.Remove(tmp)
	if _, err = db.Exec("VACUUM INTO ?", tmp); err != nil {
		return
	}
	t, err := sql.Open("sqlite", "file:"+filepath.ToSlash(putanjaURI(tmp))+"?mode=ro")
	if err != nil {
		return
	}
	var ok string
	err = t.QueryRow("PRAGMA integrity_check").Scan(&ok)
	t.Close()
	if err == nil && ok != "ok" {
		err = fmt.Errorf("provera kopije nije prošla: %s", ok)
	}
	ime = fmt.Sprintf("eFaktura-%s-%s-%s.db", f.PIB, id, sada().Format("2006-01-02-150405"))
	return
}

func putanjaURI(p string) string {
	return strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(p)
}

func hesFajla(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return h.Sum(nil), err
}

func prebaciNaDrive(tmp, cilj, ime string) error {
	if s, err := os.Stat(cilj); err != nil || !s.IsDir() {
		return fmt.Errorf("folder %s nije dostupan (da li je Google Drive pokrenut?)", cilj)
	}
	d := filepath.Join(cilj, "eFaktura kopije")
	if err := os.Mkdir(d, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	b, err := os.ReadFile(tmp)
	if err != nil {
		return err
	}
	novi := filepath.Join(d, ime)
	f, err := os.Create(novi + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(novi+".tmp", novi)
	}
	if err != nil {
		os.Remove(novi + ".tmp")
		return err
	}
	h := sha256.Sum256(b)
	if x, err := hesFajla(novi); err != nil || !bytes.Equal(x, h[:]) {
		return fmt.Errorf("upisana kopija nije ista kao original, stara nije obrisana")
	}
	// brisu se samo starije kopije ove iste baze, nikad drugi fajlovi
	pref := ime[:len("eFaktura-123456789-12345678-")]
	l, err := os.ReadDir(d)
	if err != nil {
		return err
	}
	for _, e := range l {
		if n := e.Name(); n != ime && driveIme.MatchString(n) && strings.HasPrefix(n, pref) {
			if err := os.Remove(filepath.Join(d, n)); err != nil {
				return fmt.Errorf("nova kopija je upisana, ali stara nije obrisana: %w", err)
			}
		}
	}
	return nil
}

// kopijaNaDrive vraca true ako je kopija napravljena. zakljucaj=false kad pozivalac vec drzi bravu (HTTP zahtev).
func kopijaNaDrive(obavezno, zakljucajBravu bool) (bool, error) {
	driveBrava.Lock()
	defer driveBrava.Unlock()
	if zakljucajBravu {
		brava.RLock()
	}
	tmp, cilj, ime, br, err := snimiLokalno(obavezno)
	if zakljucajBravu {
		brava.RUnlock()
	}
	if tmp != "" {
		defer os.Remove(tmp)
	}
	if err == nil && ime == "" {
		return false, nil
	}
	if err == nil {
		err = prebaciNaDrive(tmp, cilj, ime)
	}
	st := citajDrive()
	if err != nil {
		st.Greska = err.Error()
		pisiDrive(st)
		return false, greska("Kopija na Google Drive nije uspela: %v", err)
	}
	pisiDrive(driveStanje{Brojac: br, Vreme: sada().Format("2006-01-02 15:04"), Ime: ime})
	return true, nil
}

func driveKopije() []red {
	out := []red{}
	p := postavka(db, "drive_folder")
	if p == "" {
		return out
	}
	l, _ := os.ReadDir(filepath.Join(p, "eFaktura kopije"))
	for _, e := range l {
		if i, err := e.Info(); err == nil && driveIme.MatchString(e.Name()) {
			out = append(out, red{"ime": e.Name(), "vreme": i.ModTime().Format("2006-01-02 15:04"), "velicina": i.Size()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["vreme"].(string) > out[j]["vreme"].(string) })
	return out
}

// vratiSaDrive kopira fajl u lokalni folder kopija, pa vraca istim postupkom kao lokalnu kopiju
func vratiSaDrive(ime string) error {
	if !driveIme.MatchString(ime) {
		return greska("Neispravno ime kopije.")
	}
	b, err := os.ReadFile(filepath.Join(postavka(db, "drive_folder"), "eFaktura kopije", ime))
	if err != nil {
		return greska("Kopija ne može da se pročita: %v", err)
	}
	if err := os.MkdirAll(kopije(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(kopije(), ime), b, 0o600); err != nil {
		return err
	}
	return vratiKopiju(ime)
}

// nadjiDrive trazi folder Google Drive-a na uobicajenim mestima
func nadjiDrive() string {
	imena := []string{"My Drive", "Moj disk", "Мој диск", "Moj Drive", "Il mio Drive", "Meine Ablage"}
	var osn []string
	for c := 'D'; c <= 'Z'; c++ {
		osn = append(osn, string(c)+`:\`)
	}
	if h, err := os.UserHomeDir(); err == nil {
		osn = append(osn, h, filepath.Join(h, "Google Drive"))
	}
	for _, o := range osn {
		for _, i := range imena {
			if s, err := os.Stat(filepath.Join(o, i)); err == nil && s.IsDir() {
				return filepath.Join(o, i)
			}
		}
	}
	return ""
}
