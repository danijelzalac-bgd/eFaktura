package main

import (
	"database/sql"
	"testing"
)

// Pokvareni ili zlonamerni fajlovi smeju da budu odbijeni, ali ne smeju da obore program.
func FuzzIzvod(f *testing.F) {
	f.Add([]byte(`<stmtrs><curdef>RSD</curdef><acctid>1</acctid><trnlist><stmttrn><benefit>credit</benefit><dtposted>2027-01-01T00:00:00</dtposted><trnamt>1.5</trnamt></stmttrn></trnlist></stmtrs>`))
	f.Add([]byte("ST_RACUNA#DATUM_KNJ#ZNESEK_V_BREME#ZNESEK_V_DOBRO\n1#01.01.2027#1,00#\n"))
	f.Add([]byte(`<TransakcioniRacunPrivredaIzvod><Zaglavlje DatumIzvoda="01.01.2027"/><Stavke Duguje="1" Potrazuje="0"/></TransakcioniRacunPrivredaIzvod>`))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = procitajIzvod(b) })
}

func FuzzUvoz(f *testing.F) {
	f.Add([]byte(`<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2" xmlns:c="c"><c:ID>1</c:ID><c:IssueDate>2027-01-01</c:IssueDate><c:AccountingSupplierParty><c:Party><c:EndpointID>1</c:EndpointID></c:Party></c:AccountingSupplierParty><c:InvoiceLine><c:InvoicedQuantity unitCode="H87">1</c:InvoicedQuantity><c:LineExtensionAmount>5</c:LineExtensionAmount><c:Item><c:Name>x</c:Name></c:Item><c:Price><c:PriceAmount>5</c:PriceAmount></c:Price></c:InvoiceLine></Invoice>`))
	folder = f.TempDir()
	if err := otvoriBazu(); err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { db.Close() }) // Windows ne brise otvoren fajl
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = transakcija(func(x *sql.Tx) error {
			if n, err := uvezi(x, b, 0, "", ""); err == nil {
				if _, err := ucitajDok(x, n); err != nil {
					t.Error("uvezen dokument ne može da se otvori", err)
				}
			}
			return poruka("vrati")
		})
	})
}
