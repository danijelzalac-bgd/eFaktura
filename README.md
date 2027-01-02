# eFaktura

Fakturisanje, zalihe i poslovne knjige za male firme i preduzetnike u Srbiji. Jedan `.exe`, bez instalacije, a podaci ostaju na tvom računaru.

**[Preuzmi eFaktura.exe](https://github.com/danijelzalac-bgd/eFaktura/releases/latest/download/eFaktura.exe)** (Windows 10 ili 11), ili pogledaj [sva izdanja](https://github.com/danijelzalac-bgd/eFaktura/releases).

**by Danijel Zalac, 2027** · danijelzalac.bgd@gmail.com

![Faktura](slike/faktura.png)

> **Status: probna verzija.** Slanje na SEF nije još potvrđeno sa pravim API ključem. Pre prave upotrebe isprobaj na demo SEF-u i proveri knjiženja sa knjigovođom.

## Šta radi
- Predračuni, fakture, avansni računi, knjižna odobrenja i otpremnice
- NBS IPS QR kod za plaćanje na fakturi
- SEF: UBL 2.1 XML, slanje, status, preuzimanje ulaznih faktura
- Ulazne fakture, zalihe po prosečnoj ceni, uplate, blagajna
- Uvoz izvoda banke (Office Banking XML, Raiffeisen XML, Halcom TXT)
- Podaci o firmi po PIB-u iz javnog registra NBS
- Slanje mejlom sa PDF-om u prilogu
- KIF, KUF, PDV rekapitulacija, KPO, dnevnik, bruto bilans
- Lokalne rezervne kopije i kopija u Google Drive folder
- Pet tema, šest izgleda fakture, objašnjenje na svaki „?“

| Tamna tema | Pomoć |
|---|---|
| ![Tamna tema](slike/tamna-tema.png) | ![Pomoć](slike/pomoc.png) |

![Izgledi fakture](slike/izgledi-fakture.png)

## Čega nema
Plate, osnovna sredstva, fiskalna kasa, KEP, e-otpremnice, devizne fakture, evidencije PDV-a u SEF-u, više korisnika.

## Pokretanje
Windows 10 ili 11 i Edge ili Chrome. Pokreni `eFaktura.exe`. Exe nije digitalno potpisan, pa Windows može da upozori: klikni **More info**, pa **Run anyway**.

Iz koda (potreban [Go](https://go.dev/dl/) 1.25 ili noviji):

```powershell
.\napravi.ps1
```

Kratko uputstvo je u [PROCITAJ-ME.txt](PROCITAJ-ME.txt), a tehnički opis u [UPUTSTVO.md](UPUTSTVO.md).

## Kako je napravljen
Lokalni server u jeziku Go sluša samo na `127.0.0.1`, a interfejs se otvara u prozoru Edge-a. Podaci su u SQLite bazi. API ključ i lozinka za poštu šifrovani su preko Windows DPAPI. Na internet izlazi samo kad zatražiš SEF, NBS ili mejl.

Testovi (`go test .`) obuhvataju i nasumičnu simulaciju poslovanja, u kojoj se posle svakog koraka proverava da li se knjige slažu.

## Licenca
Sva prava zadržana. Kod je objavljen na uvid, a za korišćenje je potrebna dozvola autora: danijelzalac.bgd@gmail.com. Vidi [LICENSE](LICENSE).

eFaktura je nezavisan program. Nije proizvod Ministarstva finansija ni zvanični deo Sistema elektronskih faktura.
