package main

// posta.go - slanje fakture mejlom (SMTP) sa PDF-om u prilogu. PDF pravi Edge ili Chrome koji vec postoji na racunaru.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func samo465(port string) bool { return port == "465" }

// dir: da li port odmah koristi TLS (menja se samo u testu)
var dir = samo465
var smtpTLS = &tls.Config{MinVersion: tls.VersionTLS12}

func urlFajla(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// pdfDokumenta stampa dokument u PDF preko pregledaca u pozadini, u privremenom folderu
func pdfDokumenta(ctx context.Context, id int64) ([]byte, error) {
	h, err := htmlDokumenta(id, "")
	if err != nil {
		return nil, err
	}
	p := nadjiPregledac()
	if p == "" {
		return nil, greska("Za PDF je potreban Edge ili Chrome, a nije pronađen.")
	}
	d, err := os.MkdirTemp("", "efaktura-")
	if err != nil {
		return nil, err
	}
	defer func() { // pregledac ponekad jos trenutak drzi fajlove
		for i := 0; i < 10 && os.RemoveAll(d) != nil; i++ {
			time.Sleep(200 * time.Millisecond)
		}
	}()
	ul, iz := filepath.Join(d, "f.html"), filepath.Join(d, "f.pdf")
	if err := os.WriteFile(ul, h, 0o600); err != nil {
		return nil, err
	}
	ctx, kraj := context.WithTimeout(ctx, 45*time.Second)
	defer kraj()
	a := append(pdfDodatno, "--headless", "--disable-gpu", "--no-first-run", "--disable-extensions", "--no-pdf-header-footer", "--user-data-dir="+filepath.Join(d, "profil"), "--print-to-pdf="+iz, urlFajla(ul))
	c := exec.CommandContext(ctx, p, a...)
	c.WaitDelay = 2 * time.Second
	sakrij(c)
	t, err := c.CombinedOutput()
	// na Windows-u proces moze da se zavrsi pre nego sto je fajl upisan
	for i := 0; i < 50; i++ {
		if b, e := os.ReadFile(iz); e == nil && bytes.HasPrefix(b, []byte("%PDF")) && bytes.Contains(b[max(0, len(b)-64):], []byte("%%EOF")) {
			return b, nil
		}
		if ctx.Err() != nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, fmt.Errorf("pravljenje PDF-a nije uspelo: %v %s", err, skrati(string(t), 300))
}

type pismo struct {
	Za, Naslov, Tekst string
	Kopija            bool
}

func jednaLinija(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(s))
}

func b64(b []byte) string {
	s := base64.StdEncoding.EncodeToString(b)
	var o strings.Builder
	for len(s) > 76 {
		o.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	return o.String() + s + "\r\n"
}

func sastavi(od, za *mail.Address, naslov, tekst, ime string, prilog []byte) []byte {
	r := make([]byte, 16)
	_, _ = rand.Read(r)
	g := fmt.Sprintf("ef%x", r)
	dom := od.Address[strings.LastIndex(od.Address, "@")+1:]
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%x@%s>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n\r\n",
		od, za, mime.BEncoding.Encode("utf-8", jednaLinija(naslov)), time.Now().Format(time.RFC1123Z), r, dom, g)
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s", g, b64([]byte(strings.ReplaceAll(strings.ReplaceAll(tekst, "\r", ""), "\n", "\r\n"))))
	if prilog != nil {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: application/pdf; name=%q\r\nContent-Disposition: attachment; filename=%q\r\nContent-Transfer-Encoding: base64\r\n\r\n%s", g, ime, ime, b64(prilog))
	}
	fmt.Fprintf(&b, "--%s--\r\n", g)
	return b.Bytes()
}

// posalji koristi samo sifrovanu vezu: port 465 (TLS) ili STARTTLS na ostalim portovima
func posalji(ctx context.Context, p pismo, ime string, prilog []byte) error {
	srv, port, kor := postavka(db, "smtp_server"), postavka(db, "smtp_port"), postavka(db, "smtp_korisnik")
	if srv == "" || kor == "" {
		return greska("Pošta nije podešena. Popuni Podešavanja, Pošta.")
	}
	loz, err := otkljucaj(postavka(db, "smtp_lozinka"))
	if err != nil || loz == "" {
		return greska("Lozinka za poštu nije uneta ili ne može da se pročita na ovom računaru. Unesi je ponovo.")
	}
	za, err := mail.ParseAddress(jednaLinija(p.Za))
	if err != nil {
		return greska("Adresa primaoca nije ispravna.")
	}
	adr := postavka(db, "smtp_od")
	if adr == "" {
		adr = kor
	}
	od, err := mail.ParseAddress(adr)
	if err != nil {
		return greska("Tvoja e-adresa u podešavanjima pošte nije ispravna.")
	}
	od.Name = mojaFirma(db).Naziv
	tc := smtpTLS.Clone()
	tc.ServerName = srv
	dl := &net.Dialer{Timeout: 20 * time.Second}
	var c net.Conn
	if dir(port) {
		c, err = (&tls.Dialer{NetDialer: dl, Config: tc}).DialContext(ctx, "tcp", net.JoinHostPort(srv, port))
	} else {
		c, err = dl.DialContext(ctx, "tcp", net.JoinHostPort(srv, port))
	}
	if err != nil {
		return greska("Server pošte %s:%s nije dostupan: %v", srv, port, err)
	}
	_ = c.SetDeadline(time.Now().Add(90 * time.Second))
	k, err := smtp.NewClient(c, srv)
	if err != nil {
		c.Close()
		return greska("Server pošte nije odgovorio: %v", err)
	}
	defer k.Close()
	if !dir(port) {
		if ok, _ := k.Extension("STARTTLS"); !ok {
			return greska("Server ne nudi šifrovanu vezu, pa lozinka nije poslata. Probaj port 465.")
		}
		if err := k.StartTLS(tc); err != nil {
			return greska("Šifrovana veza nije uspela: %v", err)
		}
	}
	if err := k.Auth(smtp.PlainAuth("", kor, loz, srv)); err != nil {
		return greska("Server je odbio prijavu. Za Gmail je potrebna posebna lozinka za aplikacije. (%v)", err)
	}
	if err := k.Mail(od.Address); err != nil {
		return greska("Server nije prihvatio pošiljaoca: %v", err)
	}
	if err := k.Rcpt(za.Address); err != nil {
		return greska("Server nije prihvatio primaoca: %v", err)
	}
	if p.Kopija && !strings.EqualFold(za.Address, od.Address) {
		if err := k.Rcpt(od.Address); err != nil {
			return greska("Server nije prihvatio kopiju za tebe: %v", err)
		}
	}
	w, err := k.Data()
	if err != nil {
		return greska("Slanje nije uspelo: %v", err)
	}
	if _, err = w.Write(sastavi(od, za, p.Naslov, p.Tekst, ime, prilog)); err == nil {
		err = w.Close()
	}
	if err != nil {
		return greska("Slanje nije potvrđeno: %v. Proveri poslatu poštu pre ponavljanja.", err)
	}
	_ = k.Quit()
	return nil
}

var losZnak = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func imePDF(d *dokument) string {
	b := d.Broj
	if b == "" {
		b = "nacrt"
	}
	v := strings.NewReplacer("č", "c", "ž", "z", "ć", "c", "š", "s", "đ", "dj").Replace(vrste[d.Vrsta])
	return strings.Trim(losZnak.ReplaceAllString(v+"-"+b, "-"), "-") + ".pdf"
}

func posaljiDokument(ctx context.Context, id int64, p pismo) error {
	d, err := ucitajDok(db, id)
	if err != nil {
		return err
	}
	if d.Status != "proknjizen" {
		return greska("Mejlom se šalje samo proknjižen dokument.")
	}
	if strings.TrimSpace(p.Naslov) == "" {
		return greska("Upiši naslov poruke.")
	}
	pdf, err := pdfDokumenta(ctx, id)
	if err != nil {
		return err
	}
	if err := posalji(ctx, p, imePDF(d), pdf); err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO poslato(dok_id,vreme,adresa,naslov) VALUES(?,?,?,?)", id, sada().Format("2006-01-02 15:04"), jednaLinija(p.Za), jednaLinija(p.Naslov))
	return err
}
