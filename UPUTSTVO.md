# eFaktura 1.2.2

by Danijel Zalac, 2027, danijelzalac.bgd@gmail.com

## Pokretanje
1. Dupli klik na `eFaktura.exe`. Nema instalacije. Otvara se prozor u Edge-u (ili Chrome-u).
2. Exe nije digitalno potpisan, pa SmartScreen može da upozori: More info, Run anyway.
3. Unesi podatke firme, pa partnere i artikle. Početno stanje robe ide kroz Zalihe, Korekcije.
4. Program se gasi zatvaranjem prozora. Ako se otvorio u običnom pregledaču, koristi „Ugasi program“.

Prečice: F1 pomoć, F2 nova faktura, Ctrl+S čuva nacrt. Brojevi se pišu `1.234,56`.

## Kako radi
- Nacrt se slobodno menja. Proknjižen dokument je zaključan: ispravlja se knjižnim odobrenjem ili stornom.
- Knjiženje samo pravi nalog u glavnoj knjizi i menja zalihe po prosečnoj nabavnoj ceni.
- Zalihe menjaju fakture i korekcije. Otpremnica je samo papir za štampu.

## Avansi
1. Predračun, pa „Avansni račun“. Upiši primljeni iznos bez PDV-a i datum uplate, pa proknjiži.
2. Ako je uplata već uneta (ručno ili iz izvoda) na isti iznos, sama se veže. Inače klikni „Evidentiraj uplatu“.
3. Kad je posao gotov: predračun, „Napravi fakturu“. Plaćeni avans se sam ponudi i odbije od iznosa i PDV-a.
Primljeni avansni računi od dobavljača i povraćaj avansa još nisu podržani.

## Izvod banke
Novac, „Uvezi izvod banke“. Podržano: Office Banking / FX Client XML (npr. Intesa, Erste), Raiffeisen XML, Halcom TXT (npr. OTP, NLB, AIK).
Program predlaže fakturu po pozivu na broj, broju u svrsi ili partneru i iznosu. Ništa se ne upisuje dok ne potvrdiš. Isti izvod ne može da se uknjiži dva puta.

## Mejl
Podešavanja, Pošta. Za Gmail i Yahoo treba „lozinka za aplikacije“, ne obična. Fakturu šalješ dugmetom „Pošalji mejlom“, a PDF se sam prilaže. Ako faktura kasni, pripremljen je podsetnik.

## Podaci po PIB-u
„Popuni po PIB-u“ kod partnera i firme uzima naziv, matični broj, adresu i račun iz javnog registra NBS. Registar nema poštanski broj ni podatak o PDV-u, njih proveri sam.

## Izgled
Podešavanja, Izgled: pet tema programa (jedna tamna), šest izgleda fakture i boja po izboru.

## SEF
1. Na https://demoefaktura.mfin.gov.rs napravi API ključ i unesi ga u Podešavanja, SEF.
2. „Proveri vezu“, pa pošalji probnu fakturu na demo i pogledaj je na portalu.
3. Tek kad sve prođe na demo okruženju, pređi na produkciju. Produkcija traži poseban ključ.

Probaj na demo okruženju posebno: knjižno odobrenje, AE20/AE10, fakturu bez PDV-a, storno.

## Kopija na Google Drive
1. Instaliraj Google Drive za računar i prijavi se. Program nema pristup tvom Google nalogu, samo upisuje u taj folder.
2. Podešavanja, Rezervne kopije, „Pronađi sam“, pa „Sačuvaj“. Može i bilo koji drugi folder, USB ili mrežni disk.
3. Na svakih 10 minuta, ako je bilo promena, i pri gašenju pravi se nova kopija u `eFaktura kopije`. Nova se proveri, pa se stara briše.
4. Program potvrđuje upis u folder. Da li je fajl otišao na internet, vidi se na ikonici Google Drive-a.
5. Kopija nije šifrovana: ko ima pristup tvom Google nalogu, može da je otvori.
6. Novi računar: pokreni program, izaberi isti folder i klikni „Vrati“, bez unosa firme.

## Podaci, kopije, selidba
- `podaci\efaktura.db` je cela baza (SQLite). `kopije\` su rezervne kopije, automatski jednom dnevno.
- Selidba: ugasi program i prekopiraj ceo folder. Na novom računaru ponovo unesi API ključ, jer je šifrovan za Windows nalog.
- Druga firma: prekopiraj `eFaktura.exe` u poseban folder. Svaki folder ima svoju bazu.
- Ne drži folder otvoren na dva računara u isto vreme preko OneDrive-a ili mreže.
- Deinstalacija: obriši folder i `%LOCALAPPDATA%\eFaktura`.

## Nova verzija iz koda
`izvorni-kod\napravi.ps1` (treba Go). Stara verzija ostaje kao `eFaktura.stari.exe`.

| Fajl | Sadržaj |
|---|---|
| `main.go` | lokalni server, API, zaštita pristupa |
| `avansi.go` | avansni računi i odbijanje na fakturi |
| `izvod.go` | uvoz i prepoznavanje izvoda banke |
| `posta.go` | PDF i slanje mejlom |
| `nbs.go` | podaci o firmi po PIB-u |
| `drive.go` | kopija na Google Drive |
| `baza.go` | tabele, kontni plan, kopije |
| `obracun.go` | iznosi, PDV, provera PIB-a i računa |
| `dokumenti.go` | knjiženje, storno, zalihe, uplate |
| `ubl.go`, `sef.go` | XML e-fakture i veza sa SEF-om |
| `izvestaji.go`, `stampa.go` | knjige, štampa, IPS QR |
| `web\` | interfejs; svi tekstovi pomoći su u `web\pomoc.js` |
| `*_test.go` | testovi: obračun, simulacija godine, pokvareni fajlovi, pokreću se sa `go test .` |

## Čega nema u ovoj verziji
Zarade, osnovna sredstva, fiskalna kasa i KEP, e-otpremnice, primljeni avansni računi, devizne fakture, evidencije PDV-a u SEF-u, više korisnika i lozinke.
