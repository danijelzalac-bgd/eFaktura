package main

// stampa.go - A4 prikaz dokumenta za stampu i PDF, sa NBS IPS QR kodom.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

func skrati(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(strings.ReplaceAll(s, "|", " ")), " "))
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}

// ipsQR pravi tekst NBS IPS QR koda za placanje fakture; "" ako podaci nisu potpuni
func ipsQR(d *dokument, iznos int64) string {
	if d.Snimak == nil || iznos <= 0 || iznos > 99999999999999 {
		return ""
	}
	f := d.Snimak.Firma
	r := racun18(f.Racun)
	if r == "" {
		return ""
	}
	iz := strings.Replace(decimalno(iznos, 2), ".", ",", 1)
	return "K:PR|V:01|C:1|R:" + r + "|N:" + skrati(f.Naziv+", "+f.Mesto, 70) + "|I:RSD" + iz + "|SF:221|S:" + skrati(map[string]string{"PON": "Avans po predračunu ", "FAK": "Uplata po fakturi "}[d.Vrsta]+d.Broj, 35) + "|RO:97" + d.Poziv
}

func lepDatum(s string) string {
	if len(s) != 10 {
		return s
	}
	return s[8:] + "." + s[5:7] + "." + s[:4] + "."
}
func cenaTekst(c int64) string {
	if c%100 == 0 {
		return dinara(c / 100)
	}
	return dinara(c/100) + decimalno(c%100, 2)[2:]
}

var nazivKat = map[string]string{"AE20": "PDV obračunava primalac (član 10. Zakona o PDV)", "AE10": "PDV obračunava primalac (član 10. Zakona o PDV)", "Z": "Oslobođeno PDV-a sa pravom na odbitak prethodnog poreza", "E": "Oslobođeno PDV-a bez prava na odbitak prethodnog poreza",
	"O": "Nije predmet oporezivanja PDV-om", "OE": "Nije predmet oporezivanja PDV-om", "SS": "Poseban postupak oporezivanja", "R": "Izuzeto od PDV-a", "N": "Anuliranje"}

// ---- izgledi ----
// Svi izgledi koriste isti sadrzaj (sablon), a razlikuju se samo po CSS-u. Tako nijedan ne moze da izostavi podatak.

var izgledi = map[string]bool{"jasan": true, "blok": true, "kolona": true, "elegant": true, "plakat": true, "kartice": true}
var bojaOK = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var teme = map[string]bool{"zelena": true, "plava": true, "pesak": true, "siva": true, "tamna": true}

func izgledFakture() string {
	if x := postavka(db, "izgled"); izgledi[x] {
		return x
	}
	return "jasan"
}
func bojaFakture() string {
	if x := postavka(db, "boja"); bojaOK.MatchString(x) {
		return x
	}
	return "#0c6b50"
}

// boje racuna boju teksta preko akcenta i akcenat dovoljno taman za tekst na belom papiru
func boje(h string) (naBoji, tekst string) {
	n, _ := strconv.ParseUint(h[1:], 16, 32)
	c := [3]float64{float64(n >> 16 & 255), float64(n >> 8 & 255), float64(n & 255)}
	sjaj := func(c [3]float64) float64 {
		l := 0.0
		for i, k := range []float64{.2126, .7152, .0722} {
			v := c[i] / 255
			if v <= .04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+.055)/1.055, 2.4)
			}
			l += k * v
		}
		return l
	}
	naBoji = "#ffffff"
	if sjaj(c) > .30 {
		naBoji = "#14181a"
	}
	for sjaj(c) > .18 { // kontrast prema belom bar 4,5
		for i := range c {
			c[i] *= .94
		}
	}
	return naBoji, fmt.Sprintf("#%02x%02x%02x", int(c[0]), int(c[1]), int(c[2]))
}

const cssOsnova = `@page{size:A4;margin:14mm 0 13mm}@page:first{margin-top:0}
*{box-sizing:border-box;-webkit-print-color-adjust:exact;print-color-adjust:exact}html{background:#fff}
body{font:10pt/1.45 "Segoe UI",Arial,sans-serif;color:#15191b;margin:0 auto;width:210mm;padding:0 16mm}
.gl{padding-top:15mm;display:flex;justify-content:space-between;align-items:flex-start;gap:10mm}.logo{max-height:20mm;max-width:58mm;display:block;margin-bottom:3mm}
h1{margin:0;font-size:22pt;line-height:1.1;font-weight:650}.v{font-size:12.5pt;font-weight:650;line-height:1.3}.m{color:#545d61;font-size:9pt}.na{min-width:0}.fi{min-width:0}
.in{display:flex;justify-content:space-between;gap:10mm;margin-top:9mm}.ku{width:84mm}.me{display:grid;grid-template-columns:auto auto;gap:.8mm 6mm;margin:0;align-content:start}.me dt{color:#545d61}.me dd{margin:0;font-weight:600;text-align:right}
.iz{display:none}table{border-collapse:collapse}.s{width:100%;margin-top:9mm}.s th{text-align:left;font-size:8.5pt;font-weight:600;padding:2mm 1.5mm;vertical-align:bottom}.s td{padding:2.2mm 1.5mm;vertical-align:top;border-bottom:.25mm solid #dfe3e4}
.r{text-align:right!important;white-space:nowrap;font-variant-numeric:tabular-nums}.s th:first-child,.s td:first-child{padding-left:0;width:9mm;color:#545d61}.s th:last-child,.s td:last-child{padding-right:0}tr{break-inside:avoid}thead{display:table-header-group}
.dole{display:flex;justify-content:space-between;align-items:flex-start;gap:8mm;margin-top:7mm;break-inside:avoid}.pl{font-size:9pt}.pl .p{display:flex;gap:4mm}.qr{width:31mm;height:31mm;display:block;background:#fff;image-rendering:pixelated}
.zb{min-width:80mm}.zb td{padding:1mm 0 1mm 4mm}.zb td:first-child{padding-left:0}.uk td{font-size:14pt;font-weight:700;padding-top:2.5mm}.av td{color:#545d61;font-size:9pt}
.os{margin-top:5mm}.nap{margin-top:6mm;white-space:pre-line}.pot{display:flex;justify-content:space-between;margin-top:17mm;break-inside:avoid}.pot div{width:58mm;border-top:.25mm solid #7d8689;text-align:center;padding-top:1.5mm;font-size:8.5pt;color:#545d61}
.zig{position:fixed;top:42%;left:0;right:0;text-align:center;font-size:72pt;font-weight:700;color:#0001;transform:rotate(-25deg);z-index:9}`

var cssIzgled = map[string]string{
	// 1. cist: mnogo vazduha, tanke linije, boja samo na broju i iznosu
	"jasan": `.na{text-align:right;order:2}h1{font-weight:400}.br{font-size:15pt;font-weight:650;color:var(--bt)}.s th{border-bottom:.4mm solid #15191b}.uk td{border-top:.4mm solid #15191b}.uk td:last-child{color:var(--bt)}`,
	// 2. blok: zaglavlje u punoj boji do ivice papira, iznos odmah vidljiv
	"blok": `.gl{margin:0 -16mm;padding:13mm 16mm 10mm;background:var(--b);color:var(--nb)}.gl .m{color:inherit;opacity:.88}.na{text-align:right;order:2}h1{font-size:28pt}.br{font-size:14pt}.iz{display:block;margin-top:4mm;font-size:9pt}.iz b{display:block;font-size:17pt;line-height:1.2;white-space:nowrap}
.s th{background:color-mix(in srgb,var(--b) 10%,#fff);color:#15191b}.s th:first-child,.s td:first-child{padding-left:2.5mm;width:12mm}.s th:last-child,.s td:last-child{padding-right:2.5mm}.zb td:last-child{padding-right:2.5mm}.uk td{border-top:.7mm solid var(--b)}`,
	// 3. kolona: svi podaci levo, stavke i iznos desno
	"kolona": `body{padding:0 15mm 0 14mm}.gl,.in,.dole{display:contents}.fi,.ku,.me,.pl{float:left;clear:left;width:49mm}.fi{padding-top:15mm;padding-bottom:7mm}.na,.s,.zb,.os,.nap,.pot{margin-left:60mm}.na{padding-top:14mm}h1{font-size:30pt;letter-spacing:-.02em}h1.du{font-size:24pt}.br{font-size:15pt;color:var(--bt);font-weight:600}
.ku,.me,.pl{border-top:.6mm solid var(--b);padding:3mm 0 7mm}.me{grid-template-columns:1fr;gap:0}.me dd{text-align:left;margin-bottom:1.8mm}.pl:empty{display:none}.pl .p{display:block}.pl .p>div+div{margin-top:3mm}
.s{width:121mm;margin-top:13mm;font-size:9pt}.s th{border-top:.6mm solid var(--b);border-bottom:.25mm solid #9aa3a6;padding:3mm 1.2mm 2mm;white-space:normal!important}.s td{padding-left:1.2mm;padding-right:1.2mm}.s td:first-child,.s th:first-child{width:7mm}
.zb{width:80mm;margin-left:101mm;margin-top:6mm}.uk td{border-top:.6mm solid var(--b)}.pot div{width:46mm}`,
	// 4. elegant: serif, centrirano zaglavlje, siroke margine
	"elegant": `body{font-family:Constantia,Cambria,Georgia,"Times New Roman",serif;font-size:10.5pt;padding:0 23mm}.gl{display:block;text-align:center;padding-top:17mm}.logo{margin:0 auto 4mm}.fi .v{font-size:19pt;font-weight:400;color:var(--bt)}
.na{margin-top:8mm;padding:4.5mm 0;border-top:.25mm solid var(--b);border-bottom:.25mm solid var(--b);display:flex;justify-content:center;align-items:baseline;gap:3mm}h1{font-size:17pt;font-weight:400;font-style:italic}.br{font-size:17pt}.v{font-weight:600}
.s th{font-style:italic;font-weight:400;font-size:10pt;border-bottom:.25mm solid var(--b)}.s td{border-bottom:.2mm solid #e6e2da}.zb{min-width:74mm}.uk td{border-top:.25mm solid var(--b);border-bottom:.9mm double var(--b);font-weight:600;padding-bottom:2mm}.me dd{font-weight:400}`,
	// 5. plakat: ogroman naslov, debele crne linije, stroga mreza
	"plakat": `body{font-family:Bahnschrift,"Segoe UI",Arial,sans-serif}.gl{display:block;padding-top:13mm}.na{display:flex;justify-content:space-between;align-items:flex-end;gap:6mm;border-bottom:1.6mm solid #15191b;padding-bottom:3mm;margin-bottom:5mm}.gl{display:flex;flex-direction:column;gap:0}.na{order:-1;width:100%}
h1{font-size:44pt;font-weight:700;letter-spacing:-.03em;line-height:.95}h1.du{font-size:31pt}.br{font-size:26pt;font-weight:700;color:var(--bt);line-height:1;white-space:nowrap}.fi{width:100%}.in{border-top:.4mm solid #15191b;padding-top:4mm;margin-top:5mm}
.s th{border-top:1.6mm solid #15191b;border-bottom:.4mm solid #15191b;padding-top:2.5mm}.s td{border-bottom:.25mm solid #b9c0c2}.uk td{border-top:1.6mm solid #15191b;font-size:17pt}`,
	// 6. kartice: meke obojene povrsine, iznos na istaknutoj kartici
	"kartice": `.na{text-align:right;order:2}.br{font-size:13pt;color:var(--bt);font-weight:600}.in{gap:5mm}.ku,.me{background:color-mix(in srgb,var(--b) 7%,#fff);border-radius:4mm;padding:5mm 6mm}.ku{width:auto;flex:1}.me{flex:1}
.s th{background:color-mix(in srgb,var(--b) 14%,#fff)}.s th:first-child{border-radius:2.5mm 0 0 2.5mm;padding-left:4mm}.s td:first-child{padding-left:4mm;width:13mm}.s th:last-child{border-radius:0 2.5mm 2.5mm 0;padding-right:4mm}.s td:last-child{padding-right:4mm}
.pl .p{background:color-mix(in srgb,var(--b) 7%,#fff);border-radius:4mm;padding:4mm}.qr{border-radius:1.5mm}.zb{border-collapse:separate;border-spacing:0}.zb td:last-child{padding-right:4mm}.zb td:first-child{padding-left:4mm}.uk td{background:var(--b);color:var(--nb);padding:3.5mm 4mm}.uk td:first-child{border-radius:3.5mm 0 0 3.5mm}.uk td:last-child{border-radius:0 3.5mm 3.5mm 0}`,
}

var sablon = template.Must(template.New("s").Funcs(template.FuncMap{"d": lepDatum, "n": dinara, "k": kolicina, "c": cenaTekst, "neg": func(x int64) string { return dinara(-x) },
	"p": func(r int64) string {
		return strings.Replace(strings.TrimSuffix(strings.TrimRight(decimalno(r, 2), "0"), "."), ".", ",", 1)
	},
	"st": func(k string) string {
		if k == "S20" || k == "S10" {
			return k[1:] + "%"
		}
		return k
	}, "kat": func(k string) string { return nazivKat[k] }, "plus": func(a, b int) int { return a + b }}).Parse(`<!doctype html><html lang="sr-Latn"><head><meta charset="utf-8"><title>{{.Ime}} {{.D.Broj}}</title><style>{{.Osnova}}{{.Stil}}</style></head><body style="{{.Boje}}">
{{if eq .D.Status "nacrt"}}<div class="zig">NACRT</div>{{else if eq .D.Status "storniran"}}<div class="zig">STORNIRANO</div>{{end}}
<div class="gl"><div class="fi">{{if .Logo}}<img class="logo" src="{{.Logo}}" alt="">{{end}}<div class="v">{{.F.Naziv}}</div><div class="m">{{.F.Adresa}}{{if .F.Mesto}}, {{.F.PTT}} {{.F.Mesto}}{{end}}<br>PIB {{.F.PIB}}, MB {{.F.MB}}{{if .F.Racun}}<br>Tekući račun {{.F.Racun}}{{end}}{{if .F.Telefon}}<br>{{.F.Telefon}}{{end}}{{if .F.Email}}<br>{{.F.Email}}{{end}}</div></div>
<div class="na"><h1{{if .Dugo}} class="du"{{end}}>{{.Ime}}</h1><div class="br">{{if .D.Broj}}{{.D.Broj}}{{else}}bez broja{{end}}</div>{{if .Cene}}<div class="iz">{{.UkIme}}<b>{{n .Plati}} RSD</b>{{if .Rok}}{{.Rok}} {{d .D.Rok}}{{end}}</div>{{end}}</div></div>
<div class="in">{{if .D.PartnerID}}<div class="ku"><div class="m">{{.KupacIme}}</div><div class="v">{{.K.Naziv}}</div>{{.K.Adresa}}{{if .K.Mesto}}<br>{{.K.PTT}} {{.K.Mesto}}{{end}}{{if .K.PIB}}<div class="m">PIB {{.K.PIB}}{{if .K.MB}}, MB {{.K.MB}}{{end}}{{if .K.JBKJS}}<br>JBKJS {{.K.JBKJS}}{{end}}</div>{{end}}</div>{{end}}
<dl class="me"><dt>Datum izdavanja</dt><dd>{{d .D.Datum}}</dd>{{if .Mesto}}<dt>Mesto izdavanja</dt><dd>{{.Mesto}}</dd>{{end}}{{if .Racun}}<dt>{{.PrometIme}}</dt><dd>{{d .D.Promet}}</dd>{{end}}{{if .Rok}}<dt>{{.Rok}}</dt><dd>{{d .D.Rok}}</dd>{{end}}{{if .D.RefBroj}}<dt>Veza</dt><dd>{{.D.RefBroj}} od {{d .D.RefDatum}}</dd>{{end}}{{if .D.Porudzbina}}<dt>Porudžbina</dt><dd>{{.D.Porudzbina}}</dd>{{end}}{{if .D.Ugovor}}<dt>Ugovor</dt><dd>{{.D.Ugovor}}</dd>{{end}}</dl></div>
<table class="s"><thead><tr><th>Br.</th><th>Naziv</th><th class="r">Količina</th><th>JM</th>{{if .Cene}}<th class="r">Cena</th>{{if .Rabat}}<th class="r">Rabat %</th>{{end}}<th class="r">PDV</th><th class="r">Iznos bez PDV</th>{{end}}</tr></thead><tbody>
{{range $i,$s := .D.Stavke}}<tr><td>{{plus $i 1}}</td><td>{{$s.Naziv}}</td><td class="r">{{k $s.Kol}}</td><td>{{$s.JM}}</td>{{if $.Cene}}<td class="r">{{c $s.Cena}}</td>{{if $.Rabat}}<td class="r">{{p $s.Rabat}}</td>{{end}}<td class="r">{{st $s.Kat}}</td><td class="r">{{n $s.Osnovica}}</td>{{end}}</tr>{{end}}</tbody></table>
{{if .Cene}}<div class="dole"><div class="pl">{{if .Placanje}}<div class="p">{{if .QR}}<div><img class="qr" src="{{.QR}}" alt="NBS IPS QR"><div class="m">NBS IPS QR</div></div>{{end}}<div>Račun primaoca<br><b>{{.F.Racun}}</b><br>Model i poziv na broj<br><b>97 {{.D.Poziv}}</b></div></div>{{end}}</div>
<table class="zb">{{range .D.Zbir.Grupe}}<tr><td>Osnovica {{st .Kat}}</td><td class="r">{{n .Osnovica}}</td></tr>{{if .PDV}}<tr><td>PDV {{st .Kat}}</td><td class="r">{{n .PDV}}</td></tr>{{end}}{{end}}{{if .D.Avansi}}<tr><td><b>Ukupno</b></td><td class="r"><b>{{n .D.Zbir.Ukupno}}</b></td></tr>{{range .D.Avansi}}<tr><td>Avans {{.Broj}} od {{d .Datum}}</td><td class="r">{{neg .Iznos}}</td></tr>{{range .Grupe}}{{if .PDV}}<tr class="av"><td>osnovica {{n .Osnovica}}, PDV {{st .Kat}} {{n .PDV}}</td><td></td></tr>{{end}}{{end}}{{end}}<tr><td>PDV umanjen za avans</td><td class="r">{{n .PdvPosle}}</td></tr>{{end}}<tr class="uk"><td>{{.UkIme}}</td><td class="r">{{n .Plati}} RSD</td></tr></table></div>
<div class="os">{{range .D.Zbir.Grupe}}{{if kat .Kat}}<div class="m">{{.Kat}}: {{kat .Kat}}{{if .Razlog}} ({{.Razlog}}){{end}}.</div>{{end}}{{end}}</div>{{end}}
{{if .Nap}}<div class="nap">{{.Nap}}</div>{{end}}
<div class="pot"><div>{{if .Otp}}Robu izdao{{else}}Izdao{{end}}</div><div>{{if .Otp}}Robu primio{{else}}Primio{{end}}</div></div></body></html>`))

// primerDokumenta sluzi za pregled izgleda u podesavanjima
func primerDokumenta() *dokument {
	f := mojaFirma(db)
	if f.Naziv == "" {
		f = firma{Naziv: "Tvoja firma", PIB: "100000000", MB: "12345678", Adresa: "Glavna 5", PTT: "21000", Mesto: "Novi Sad", Racun: "160-123456-54", PDV: true}
	}
	dan := sada()
	id := int64(1)
	k := "S20"
	r := ""
	if !f.PDV {
		k, r = "SS", "PDV-RS-33"
	}
	d := &dokument{Vrsta: "FAK", Status: "proknjizen", Broj: "24/" + dan.Format("2006"), Datum: dan.Format("2006-01-02"), Promet: dan.Format("2006-01-02"), Rok: dan.AddDate(0, 0, 15).Format("2006-01-02"), PartnerID: &id,
		Snimak: &snimak{Firma: f, Partner: firma{Naziv: "Gradnja Plus d.o.o.", PIB: "123456789", MB: "12345678", Adresa: "Bulevar oslobođenja 12", PTT: "11000", Mesto: "Beograd"}}, Poziv: pozivNaBroj(dan.Format("2006") + "124"),
		Stavke: []stavka{{Naziv: "Ugradnja razvodnog ormana", JM: "sat", Kol: 6000, Cena: 32000000, Kat: k, Razlog: r}, {Naziv: "Automatski osigurač 16 A", JM: "kom", Kol: 12000, Cena: 6500000, Rabat: 500, Kat: k, Razlog: r}, {Naziv: "Kabl PP-Y 3x2,5", JM: "m", Kol: 85000, Cena: 1450000, Kat: k, Razlog: r}}}
	d.Zbir = saberi(d.Stavke, nil, nil)
	return d
}

func stampa(w http.ResponseWriter, r *http.Request, id int64) {
	var b []byte
	var err error
	if r.PathValue("id") == "primer" {
		b, err = htmlOd(primerDokumenta(), r.URL.Query().Get("izgled"), r.URL.Query().Get("boja"))
	} else {
		b, err = htmlDokumenta(id, "")
	}
	if err != nil {
		http.Error(w, err.Error(), 404)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func htmlDokumenta(id int64, izgled string) ([]byte, error) {
	d, err := ucitajDok(db, id)
	if err != nil {
		return nil, err
	}
	return htmlOd(d, izgled, "")
}

func htmlOd(d *dokument, izgled, boja string) ([]byte, error) {
	if !izgledi[izgled] {
		izgled = izgledFakture()
	}
	if !bojaOK.MatchString(boja) {
		boja = bojaFakture()
	}
	s := d.Snimak
	if s == nil {
		s = &snimak{Firma: mojaFirma(db)}
		if d.PartnerID != nil {
			s.Partner, _ = ucitajPartnera(db, *d.PartnerID)
		}
	}
	nb, bt := boje(boja)
	_, pdv := sumaGrupa(d.umanjeneGrupe())
	p := map[string]any{"D": d, "F": s.Firma, "K": s.Partner, "Ime": vrste[d.Vrsta], "Dugo": len(vrste[d.Vrsta]) > 11, "Cene": d.Vrsta != "OTP", "Otp": d.Vrsta == "OTP", "Racun": d.Vrsta != "PON" && d.Vrsta != "OTP" && d.Vrsta != "KOR",
		"KupacIme": "Kupac", "UkIme": "Ukupno", "PrometIme": "Datum prometa", "Logo": template.URL(postavka(db, "logo")), "Plati": d.Zbir.Ukupno - d.Avans, "PdvPosle": pdv,
		"Osnova": template.CSS(cssOsnova), "Stil": template.CSS(cssIzgled[izgled]), "Boje": template.CSS("--b:" + boja + ";--nb:" + nb + ";--bt:" + bt)}
	p["Mesto"] = d.Mesto
	if d.Mesto == "" {
		p["Mesto"] = s.Firma.Mesto
	}
	rab := false
	for _, x := range d.Stavke {
		rab = rab || x.Rabat > 0
	}
	p["Rabat"] = rab
	nap := []string{d.Napomena}
	switch d.Vrsta {
	case "FAK":
		p["Rok"], p["UkIme"] = "Rok plaćanja", "Za uplatu"
		if x := postavka(db, "napomena"); x != "" {
			nap = append(nap, x)
		}
	case "PON":
		p["Rok"] = "Važi do"
	case "AVR":
		p["PrometIme"], p["UkIme"] = "Datum uplate avansa", "Primljen avans"
	case "UFK", "UKO":
		p["KupacIme"] = "Dobavljač"
		p["Rok"] = "Rok plaćanja"
	}
	if !s.Firma.PDV && (d.Vrsta == "FAK" || d.Vrsta == "AVR" || d.Vrsta == "PON") {
		nap = append(nap, "Izdavalac nije obveznik PDV-a.")
	}
	p["Nap"] = strings.TrimSpace(strings.Join(nap, "\n"))
	if d.Status == "proknjizen" && (d.Vrsta == "FAK" || d.Vrsta == "PON") && d.Zbir.Ukupno > d.Avans && s.Firma.Racun != "" {
		p["Placanje"] = true
		if t := ipsQR(d, d.Zbir.Ukupno-d.Avans); t != "" {
			if b, err := qrcode.Encode(t, qrcode.Medium, 400); err == nil {
				p["QR"] = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(b))
			}
		}
	}
	var b bytes.Buffer
	err := sablon.Execute(&b, p)
	return b.Bytes(), err
}
