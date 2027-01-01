package main

// ubl.go - pravljenje i citanje UBL 2.1 XML-a po srpskoj specifikaciji (SRBDT).

import (
	"bytes"
	"database/sql"
	"encoding/xml"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

const srbdt = "urn:cen.eu:en16931:2017#compliant#urn:mfin.gov.rs:srbdt:2022"

// sifre jedinica mere po UN/ECE Rec 20
var jedinice = map[string]string{"kom": "H87", "kg": "KGM", "g": "GRM", "t": "TNE", "m": "MTR", "m2": "MTK", "m3": "MTQ", "km": "KMT", "l": "LTR", "sat": "HUR", "h": "HUR",
	"dan": "DAY", "mes": "MON", "god": "ANN", "kompl": "SET", "pak": "PK", "usl": "C62", "kwh": "KWH", "min": "MIN"}
var jediniceNazad = map[string]string{"H87": "kom", "C62": "kom", "EA": "kom", "KGM": "kg", "GRM": "g", "TNE": "t", "MTR": "m", "MTK": "m2", "MTQ": "m3", "KMT": "km", "LTR": "l", "HUR": "sat",
	"DAY": "dan", "MON": "mes", "ANN": "god", "SET": "kompl", "PK": "pak", "XPK": "pak", "KWH": "kwh", "MIN": "min"}

type pisac struct{ b bytes.Buffer }

func bezbedno(s string) string { // izbacuje znakove koji nisu dozvoljeni u XML-u i escape-uje ostale
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return strings.NewReplacer("&#34;", "&quot;", "&#39;", "&apos;", "\uFFFD", "").Replace(b.String())
}
func (p *pisac) t(tag, v string, atr ...string) {
	if v == "" {
		return
	}
	p.b.WriteString("<" + tag)
	for i := 0; i+1 < len(atr); i += 2 {
		fmt.Fprintf(&p.b, ` %s="%s"`, atr[i], atr[i+1])
	}
	p.b.WriteString(">" + bezbedno(v) + "</" + strings.Fields(tag)[0] + ">")
}
func (p *pisac) o(tag string)          { p.b.WriteString("<" + tag + ">") }
func (p *pisac) z(tag string)          { p.b.WriteString("</" + tag + ">") }
func (p *pisac) n(tag string, x int64) { p.t(tag, decimalno(x, 2), "currencyID", "RSD") }

func (p *pisac) strana(f firma) {
	p.o("cac:Party")
	p.t("cbc:EndpointID", f.PIB, "schemeID", "9948")
	if f.JBKJS != "" {
		p.o("cac:PartyIdentification")
		p.t("cbc:ID", "JBKJS:"+f.JBKJS)
		p.z("cac:PartyIdentification")
	}
	p.o("cac:PartyName")
	p.t("cbc:Name", f.Naziv)
	p.z("cac:PartyName")
	p.o("cac:PostalAddress")
	p.t("cbc:StreetName", f.Adresa)
	p.t("cbc:CityName", f.Mesto)
	p.t("cbc:PostalZone", f.PTT)
	p.b.WriteString("<cac:Country><cbc:IdentificationCode>RS</cbc:IdentificationCode></cac:Country>")
	p.z("cac:PostalAddress")
	p.o("cac:PartyTaxScheme")
	p.t("cbc:CompanyID", "RS"+f.PIB)
	p.b.WriteString("<cac:TaxScheme><cbc:ID>VAT</cbc:ID></cac:TaxScheme>")
	p.z("cac:PartyTaxScheme")
	p.o("cac:PartyLegalEntity")
	p.t("cbc:RegistrationName", f.Naziv)
	p.t("cbc:CompanyID", f.MB)
	p.z("cac:PartyLegalEntity")
	if f.Email != "" || f.Telefon != "" {
		p.o("cac:Contact")
		p.t("cbc:Telephone", f.Telefon)
		p.t("cbc:ElectronicMail", f.Email)
		p.z("cac:Contact")
	}
	p.z("cac:Party")
}

// u XML-u je S20 -> ID "S" i 20%, ostale kategorije idu pod svojom oznakom i 0%
func (p *pisac) kategorija(tag, kat, razlog string) {
	p.o(tag)
	id, st := kat, "0"
	if kat == "S20" || kat == "S10" {
		id, st = "S", kat[1:]
	}
	p.t("cbc:ID", id)
	p.t("cbc:Percent", st)
	p.t("cbc:TaxExemptionReasonCode", razlog)
	p.b.WriteString("<cac:TaxScheme><cbc:ID>VAT</cbc:ID></cac:TaxScheme>")
	p.z(tag)
}

func (p *pisac) porez(gr []grupa) {
	_, pdv := sumaGrupa(gr)
	p.o("cac:TaxTotal")
	p.n("cbc:TaxAmount", pdv)
	for _, g := range gr {
		p.o("cac:TaxSubtotal")
		p.n("cbc:TaxableAmount", g.Osnovica)
		p.n("cbc:TaxAmount", g.PDV)
		p.kategorija("cac:TaxCategory", g.Kat, g.Razlog)
		p.z("cac:TaxSubtotal")
	}
	p.z("cac:TaxTotal")
}

// prosirenje je srpski dodatak UBL-u: iskorisceni avansi i umanjeni iznosi na konacnoj fakturi
func (p *pisac) prosirenje(d *dokument) {
	if len(d.Avansi) == 0 {
		return
	}
	for _, t := range []string{"cec:UBLExtensions", "cec:UBLExtension", "cec:ExtensionContent", "sbt:SrbDtExt"} {
		p.o(t)
	}
	for _, a := range d.Avansi {
		p.o("sbt:InvoicedPrepaymentAmount")
		p.t("cbc:ID", a.Broj)
		p.porez(a.Grupe)
		p.z("sbt:InvoicedPrepaymentAmount")
	}
	g := d.umanjeneGrupe()
	o, _ := sumaGrupa(g)
	p.o("sbt:ReducedTotals")
	p.porez(g)
	p.o("cac:LegalMonetaryTotal")
	p.n("cbc:TaxExclusiveAmount", o)
	p.n("cbc:TaxInclusiveAmount", d.Zbir.Ukupno-d.Avans)
	p.n("cbc:PayableAmount", d.Zbir.Ukupno-d.Avans)
	p.z("cac:LegalMonetaryTotal")
	p.z("sbt:ReducedTotals")
	for _, t := range []string{"sbt:SrbDtExt", "cec:ExtensionContent", "cec:UBLExtension", "cec:UBLExtensions"} {
		p.z(t)
	}
}

// napraviUBL vraca XML za proknjizenu fakturu ili knjizno odobrenje
func napraviUBL(u upit, d *dokument) ([]byte, error) {
	if (d.Vrsta != "FAK" && d.Vrsta != "KO" && d.Vrsta != "AVR") || d.Snimak == nil {
		return nil, greska("E-faktura se pravi samo od proknjižene fakture, avansnog računa ili knjižnog odobrenja.")
	}
	f, k := d.Snimak.Firma, d.Snimak.Partner
	var fali []string
	for _, x := range [][2]string{{f.Naziv, "naziv firme"}, {f.PIB, "PIB firme"}, {f.MB, "matični broj firme"}, {f.Mesto, "mesto firme"}, {f.Racun, "tekući račun firme"},
		{k.PIB, "PIB kupca"}, {k.MB, "matični broj kupca"}, {k.Mesto, "mesto kupca"}} {
		if x[0] == "" {
			fali = append(fali, x[1])
		}
	}
	if len(fali) > 0 {
		return nil, greska("Za e-fakturu nedostaje: %s. Podaci se uzimaju sa dana knjiženja, pa ih posle dopune treba uneti na novom dokumentu.", strings.Join(fali, ", "))
	}
	for i, s := range d.Stavke {
		if s.Kat[0] != 'S' || s.Kat == "SS" {
			if s.Razlog == "" {
				return nil, greska("Stavka %d (%s) nema šifru osnova za oslobođenje, npr. PDV-RS-33.", i+1, s.Kat)
			}
		}
	}
	koren, tip, lin, kolT := "Invoice", "InvoiceTypeCode", "cac:InvoiceLine", "cbc:InvoicedQuantity"
	sifra := "380"
	if d.Vrsta == "KO" {
		koren, tip, lin, kolT, sifra = "CreditNote", "CreditNoteTypeCode", "cac:CreditNoteLine", "cbc:CreditedQuantity", "381"
	}
	if d.Vrsta == "AVR" {
		sifra = "386"
	}
	p := &pisac{}
	p.b.WriteString(xml.Header)
	fmt.Fprintf(&p.b, `<%s xmlns="urn:oasis:names:specification:ubl:schema:xsd:%s-2" xmlns:cac="urn:oasis:names:specification:ubl:schema:xsd:CommonAggregateComponents-2" xmlns:cbc="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2" xmlns:cec="urn:oasis:names:specification:ubl:schema:xsd:CommonExtensionComponents-2" xmlns:sbt="http://mfin.gov.rs/srbdt/srbdtext">`, koren, koren)
	p.prosirenje(d)
	p.t("cbc:CustomizationID", srbdt)
	p.t("cbc:ID", d.Broj)
	p.t("cbc:IssueDate", d.Datum)
	if d.Vrsta == "FAK" {
		p.t("cbc:DueDate", d.Rok)
	} else if d.Vrsta == "AVR" {
		p.t("cbc:DueDate", d.Promet) // kod avansa je ovo datum uplate, tada nastaje PDV obaveza
	}
	p.t("cbc:"+tip, sifra)
	p.t("cbc:Note", d.Napomena)
	p.t("cbc:DocumentCurrencyCode", "RSD")
	if d.Vrsta != "KO" {
		ob := postavka(u, "pdv_obaveza")
		if ob == "" {
			ob = "35"
		}
		if d.Vrsta == "AVR" {
			ob = "432"
		}
		p.o("cac:InvoicePeriod")
		p.t("cbc:DescriptionCode", ob)
		p.z("cac:InvoicePeriod")
	}
	if d.Porudzbina != "" {
		p.o("cac:OrderReference")
		p.t("cbc:ID", d.Porudzbina)
		p.z("cac:OrderReference")
	}
	if d.Vrsta == "KO" {
		p.o("cac:BillingReference")
		p.o("cac:InvoiceDocumentReference")
		p.t("cbc:ID", d.RefBroj)
		p.t("cbc:IssueDate", d.RefDatum)
		p.z("cac:InvoiceDocumentReference")
		p.z("cac:BillingReference")
	}
	for _, a := range d.Avansi {
		p.o("cac:BillingReference")
		p.o("cac:InvoiceDocumentReference")
		p.t("cbc:ID", a.Broj)
		p.t("cbc:IssueDate", a.Datum)
		p.z("cac:InvoiceDocumentReference")
		p.z("cac:BillingReference")
	}
	if d.Ugovor != "" {
		p.o("cac:ContractDocumentReference")
		p.t("cbc:ID", d.Ugovor)
		p.z("cac:ContractDocumentReference")
	}
	p.o("cac:AccountingSupplierParty")
	p.strana(f)
	p.z("cac:AccountingSupplierParty")
	p.o("cac:AccountingCustomerParty")
	p.strana(k)
	p.z("cac:AccountingCustomerParty")
	if d.Vrsta != "AVR" {
		p.o("cac:Delivery")
		p.t("cbc:ActualDeliveryDate", d.Promet)
		p.z("cac:Delivery")
	}
	p.o("cac:PaymentMeans")
	p.t("cbc:PaymentMeansCode", "30")
	p.t("cbc:PaymentID", "(mod97) "+d.Poziv)
	p.o("cac:PayeeFinancialAccount")
	p.t("cbc:ID", f.Racun)
	p.z("cac:PayeeFinancialAccount")
	p.z("cac:PaymentMeans")
	p.porez(d.Zbir.Grupe)
	p.o("cac:LegalMonetaryTotal")
	p.n("cbc:LineExtensionAmount", d.Zbir.Osnovica)
	p.n("cbc:TaxExclusiveAmount", d.Zbir.Osnovica)
	p.n("cbc:TaxInclusiveAmount", d.Zbir.Ukupno)
	p.n("cbc:AllowanceTotalAmount", 0)
	p.n("cbc:PrepaidAmount", d.Avans)
	p.n("cbc:PayableAmount", d.Zbir.Ukupno-d.Avans)
	p.z("cac:LegalMonetaryTotal")
	for i := range d.Stavke {
		s := &d.Stavke[i]
		p.o(lin)
		p.t("cbc:ID", fmt.Sprint(i+1))
		jm := jedinice[strings.ToLower(strings.TrimSuffix(s.JM, "."))]
		if jm == "" {
			jm = "H87"
		}
		p.t(kolT, decimalno(s.Kol, 3), "unitCode", jm)
		p.n("cbc:LineExtensionAmount", s.Osnovica)
		if s.Rabat > 0 {
			p.o("cac:AllowanceCharge")
			p.t("cbc:ChargeIndicator", "false")
			p.t("cbc:AllowanceChargeReason", "Rabat")
			p.t("cbc:MultiplierFactorNumeric", decimalno(s.Rabat, 2))
			p.n("cbc:Amount", s.bruto()-s.Osnovica)
			p.n("cbc:BaseAmount", s.bruto())
			p.z("cac:AllowanceCharge")
		}
		p.o("cac:Item")
		p.t("cbc:Name", s.Naziv)
		p.kategorija("cac:ClassifiedTaxCategory", s.Kat, "")
		p.z("cac:Item")
		p.o("cac:Price")
		p.t("cbc:PriceAmount", decimalno(s.Cena, 4), "currencyID", "RSD")
		p.z("cac:Price")
		p.z(lin)
	}
	p.z(koren)
	return p.b.Bytes(), nil
}

// ---- citanje primljenih e-faktura ----

type xKat struct {
	ID     string `xml:"ID"`
	Proc   string `xml:"Percent"`
	Razlog string `xml:"TaxExemptionReasonCode"`
}
type xPopust struct {
	Dodatak string `xml:"ChargeIndicator"`
	Iznos   string `xml:"Amount"`
	Razlog  string `xml:"AllowanceChargeReason"`
	Kat     xKat   `xml:"TaxCategory"`
}
type xKol struct {
	V  string `xml:",chardata"`
	JM string `xml:"unitCode,attr"`
}
type xStavka struct {
	Kol1  xKol   `xml:"InvoicedQuantity"`
	Kol2  xKol   `xml:"CreditedQuantity"`
	Iznos string `xml:"LineExtensionAmount"`
	Naziv string `xml:"Item>Name"`
	Kat   xKat   `xml:"Item>ClassifiedTaxCategory"`
	Cena  string `xml:"Price>PriceAmount"`
	Baza  string `xml:"Price>BaseQuantity"`
}
type xFaktura struct {
	XMLName xml.Name
	Broj    string   `xml:"ID"`
	Datum   string   `xml:"IssueDate"`
	Rok     string   `xml:"DueDate"`
	Tip1    string   `xml:"InvoiceTypeCode"`
	Nap     []string `xml:"Note"`
	Valuta  string   `xml:"DocumentCurrencyCode"`
	Promet  string   `xml:"Delivery>ActualDeliveryDate"`
	Ref     []string `xml:"BillingReference>InvoiceDocumentReference>ID"`
	Kupac   string   `xml:"AccountingCustomerParty>Party>EndpointID"`
	Prod    struct {
		PIB    string `xml:"EndpointID"`
		Ime    string `xml:"PartyName>Name"`
		Ulica  string `xml:"PostalAddress>StreetName"`
		Mesto  string `xml:"PostalAddress>CityName"`
		PTT    string `xml:"PostalAddress>PostalZone"`
		PorBr  string `xml:"PartyTaxScheme>CompanyID"`
		Naziv  string `xml:"PartyLegalEntity>RegistrationName"`
		MB     string `xml:"PartyLegalEntity>CompanyID"`
		Email  string `xml:"Contact>ElectronicMail"`
		Racuni string
	} `xml:"AccountingSupplierParty>Party"`
	Racun  []string  `xml:"PaymentMeans>PayeeFinancialAccount>ID"`
	Popust []xPopust `xml:"AllowanceCharge"`
	Porez  []struct {
		Iznos string `xml:"TaxAmount"`
		Gr    []struct {
			Iznos string `xml:"TaxAmount"`
			Kat   xKat   `xml:"TaxCategory"`
		} `xml:"TaxSubtotal"`
	} `xml:"TaxTotal"`
	Ukupno  string    `xml:"LegalMonetaryTotal>TaxInclusiveAmount"`
	Avans   string    `xml:"LegalMonetaryTotal>PrepaidAmount"`
	Placa   string    `xml:"LegalMonetaryTotal>PayableAmount"`
	Stavke1 []xStavka `xml:"InvoiceLine"`
	Stavke2 []xStavka `xml:"CreditNoteLine"`
}

// citaj pretvara decimalni tekst u ceo broj sa n decimala
func citaj(s string, n int) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || len(s) > 40 || strings.ContainsAny(s, "/eE") {
		return 0, false
	}
	m := big.NewInt(1)
	for i := 0; i < n; i++ {
		m.Mul(m, big.NewInt(10))
	}
	r.Mul(r, new(big.Rat).SetInt(m))
	z, _ := new(big.Int).SetString(r.FloatString(0), 10)
	if !z.IsInt64() {
		return 0, false
	}
	return z.Int64(), true
}

func izUBLkat(k xKat) string {
	id := strings.ToUpper(strings.NewReplacer("А", "A", "Е", "E").Replace(strings.TrimSpace(k.ID))) // cirilicna slova
	if id == "S" {
		if p, _ := citaj(k.Proc, 0); p == 10 {
			return "S10"
		}
		return "S20"
	}
	if id == "AE" {
		id = "AE20"
	}
	if _, ok := kategorije[id]; !ok {
		return "O"
	}
	return id
}

func procitajUBL(b []byte) (*xFaktura, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		t, err := dec.Token()
		if err != nil {
			return nil, greska("U fajlu nije pronađena UBL faktura.")
		}
		if s, ok := t.(xml.StartElement); ok && (s.Name.Local == "Invoice" || s.Name.Local == "CreditNote") && strings.Contains(s.Name.Space, "ubl") {
			x := &xFaktura{}
			if err := dec.DecodeElement(x, &s); err != nil {
				return nil, greska("XML nije ispravan: %v", err)
			}
			return x, nil
		}
	}
}

// uvezi pravi nacrt ulazne fakture iz XML-a. sefID je 0 kad se fajl ucitava rucno.
func uvezi(tx *sql.Tx, b []byte, sefID int64, sefStatus, okr string) (int64, error) {
	x, err := procitajUBL(b)
	if err != nil {
		return 0, err
	}
	pib := strings.TrimSpace(x.Prod.PIB)
	if pib == "" {
		pib = strings.TrimPrefix(strings.TrimSpace(x.Prod.PorBr), "RS")
	}
	if pib == "" {
		return 0, greska("Faktura %s nema PIB dobavljača.", x.Broj)
	}
	f := mojaFirma(tx)
	if x.Kupac != "" && f.PIB != "" && strings.TrimSpace(x.Kupac) != f.PIB {
		return 0, greska("Faktura %s nije izdata tvojoj firmi (PIB kupca je %s).", x.Broj, x.Kupac)
	}
	if x.Valuta != "" && x.Valuta != "RSD" {
		return 0, greska("Faktura %s je u valuti %s. Podržan je samo RSD.", x.Broj, x.Valuta)
	}
	if strings.TrimSpace(x.Tip1) == "386" {
		return 0, greska("Faktura %s je avansna. Avansni računi još nisu podržani, unesi je ručno.", x.Broj)
	}
	vrsta := "UFK"
	if x.XMLName.Local == "CreditNote" {
		vrsta = "UKO"
	}
	var pid int64
	err = tx.QueryRow("SELECT id FROM partneri WHERE pib=? ORDER BY aktivan DESC,id LIMIT 1", pib).Scan(&pid)
	if err == sql.ErrNoRows {
		ime := x.Prod.Naziv
		if ime == "" {
			ime = x.Prod.Ime
		}
		rac := ""
		if len(x.Racun) > 0 {
			rac = x.Racun[0]
		}
		r, e := tx.Exec("INSERT INTO partneri(naziv,pib,mb,adresa,ptt,mesto,email,racun) VALUES(?,?,?,?,?,?,?,?)", ime, pib, x.Prod.MB, x.Prod.Ulica, x.Prod.PTT, x.Prod.Mesto, x.Prod.Email, rac)
		if e != nil {
			return 0, e
		}
		pid, _ = r.LastInsertId()
	} else if err != nil {
		return 0, err
	}
	if n, _ := broj(tx, "SELECT COUNT(*) FROM dokumenti WHERE vrsta=? AND broj=? AND partner_id=? AND status<>'storniran'", vrsta, strings.TrimSpace(x.Broj), pid); n > 0 {
		return 0, greska("Račun %s je već unet.", x.Broj)
	}
	d := &dokument{Vrsta: vrsta, Broj: strings.TrimSpace(x.Broj), Datum: x.Datum, Promet: x.Promet, Rok: x.Rok, PartnerID: &pid, Napomena: strings.Join(x.Nap, "\n"), Odbitak: f.PDV, Vraca: true}
	los := false
	c := func(s string, n int) int64 {
		v, ok := citaj(s, n)
		los = los || !ok
		return v
	}
	for _, s := range append(x.Stavke1, x.Stavke2...) {
		k := s.Kol1
		if k.V == "" {
			k = s.Kol2
		}
		st := stavka{Naziv: s.Naziv, JM: jediniceNazad[k.JM], Kol: c(k.V, 3), Cena: c(s.Cena, 4), Kat: izUBLkat(s.Kat), Osnovica: c(s.Iznos, 2), Fiks: true}
		if st.JM == "" {
			st.JM = "kom"
		}
		if q := c(s.Baza, 3); q > 0 && q != 1000 {
			st.Cena = podeli(puta(st.Cena, 1000), q)
		}
		if st.Kol <= 0 {
			st.Kol = 1000
		}
		if st.Naziv == "" {
			st.Naziv = "Stavka"
		}
		d.Stavke = append(d.Stavke, st)
	}
	for _, a := range x.Popust {
		z := c(a.Iznos, 2)
		ime := "Trošak na nivou fakture"
		if strings.TrimSpace(a.Dodatak) != "true" {
			z, ime = -z, "Popust na nivou fakture"
		}
		if z != 0 {
			d.Stavke = append(d.Stavke, stavka{Naziv: ime, JM: "kom", Kol: 1000, Cena: z * 100, Kat: izUBLkat(a.Kat), Osnovica: z, Fiks: true})
		}
	}
	// PDV se preuzima tacno kako ga je dobavljac iskazao
	p20, p10 := int64(0), int64(0)
	razl := map[string]string{}
	for _, t := range x.Porez {
		for _, g := range t.Gr {
			k := izUBLkat(g.Kat)
			razl[k] = g.Kat.Razlog
			switch k {
			case "S20":
				p20 += c(g.Iznos, 2)
			case "S10":
				p10 += c(g.Iznos, 2)
			}
		}
	}
	for i := range d.Stavke {
		d.Stavke[i].Razlog = razl[d.Stavke[i].Kat]
	}
	d.Pdv20Fix, d.Pdv10Fix = &p20, &p10
	uk, av := c(x.Ukupno, 2), c(x.Avans, 2)
	if los {
		return 0, greska("Faktura %s ima iznos koji ne može da se pročita.", x.Broj)
	}
	dodaj := func(s string) { d.Napomena = strings.TrimSpace(s + "\n" + d.Napomena) }
	if len(x.Ref) > 0 {
		sort.Strings(x.Ref)
		dodaj("Veza sa računom: " + strings.Join(x.Ref, ", "))
		if vrsta == "UKO" {
			var r int64
			if tx.QueryRow("SELECT id FROM dokumenti WHERE vrsta='UFK' AND broj=? AND partner_id=? AND status='proknjizen'", x.Ref[0], pid).Scan(&r) == nil {
				d.RefID = &r
			}
		}
	}
	if av != 0 {
		dodaj("PAŽNJA: avansno plaćeno " + dinara(av) + ", za uplatu " + dinara(c(x.Placa, 2)) + ". Avans proveri ručno.")
	}
	if z := saberi(d.Stavke, d.Pdv20Fix, d.Pdv10Fix); z.Ukupno != uk {
		dodaj("PAŽNJA: zbir stavki " + dinara(z.Ukupno) + " se ne slaže sa iznosom na e-fakturi " + dinara(uk) + ". Proveri pre knjiženja.")
	}
	if err := sacuvajDok(tx, d); err != nil {
		return 0, err
	}
	_, err = tx.Exec("UPDATE dokumenti SET xml=?,sef_id=?,sef_status=?,sef_okr=? WHERE id=?", string(b), sefID, sefStatus, okr, d.ID)
	return d.ID, err
}
