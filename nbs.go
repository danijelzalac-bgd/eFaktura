package main

// nbs.go - podaci o firmi po PIB-u iz javne pretrage racuna Narodne banke Srbije.
// Jedan upit na klik korisnika. Ako NBS promeni stranicu, podaci se unose rucno.

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	nbsAdresa = "https://webappcenter.nbs.rs/PnWebApp/CompanyAccount/CompanyAccountResident"
	nbsRed    = regexp.MustCompile(`(?s)<tr>(.*?)</tr>`)
	nbsPolje  = regexp.MustCompile(`(?s)<td data-title="([^"]*)"[^>]*>(.*?)</td>`)
	nbsTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	nbsPosta  = regexp.MustCompile(`\s+\d{1,2}$`)
)

func nbsCitaj(s, pib string) red {
	var o red
	racuni := []string{}
	for _, r := range nbsRed.FindAllStringSubmatch(s, -1) {
		p := map[string]string{}
		for _, c := range nbsPolje.FindAllStringSubmatch(r[1], -1) {
			p[html.UnescapeString(c[1])] = strings.Join(strings.Fields(html.UnescapeString(nbsTag.ReplaceAllString(c[2], " "))), " ")
		}
		if p["Порески број"] != pib {
			continue
		}
		if o == nil {
			o = red{"naziv": p["Назив корисника рачуна"], "mb": p["Матични број"], "pib": pib, "adresa": p["Адреса"], "mesto": nbsPosta.ReplaceAllString(p["Место"], ""), "delatnost": p["Делатност"]}
		}
		if x := p["Рачун"]; racun18(x) != "" && strings.EqualFold(p["Статус"], "Укључен") {
			racuni = append(racuni, x)
		}
	}
	if o != nil {
		o["racuni"] = racuni
	}
	return o
}

func nbsFirma(ctx context.Context, pib string) (red, error) {
	if !pibOK(pib) {
		return nil, greska("PIB nije ispravan (kontrolna cifra se ne slaže).")
	}
	q := url.Values{"isSearchExecuted": {"true"}, "CompanyTaxCode": {pib}, "TypeID": {"1"}, "Pagging.CurrentPage": {"1"}, "Pagging.PageSize": {"50"}}
	r, err := http.NewRequestWithContext(ctx, "GET", nbsAdresa+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	k := http.Client{Timeout: 20 * time.Second}
	o, err := k.Do(r)
	if err != nil {
		return nil, greska("Sajt NBS nije dostupan. Unesi podatke ručno.")
	}
	defer o.Body.Close()
	b, err := io.ReadAll(io.LimitReader(o.Body, 5<<20))
	if err != nil || o.StatusCode != 200 {
		return nil, greska("Sajt NBS je vratio grešku %d. Unesi podatke ručno.", o.StatusCode)
	}
	f := nbsCitaj(string(b), pib)
	if f == nil {
		return nil, greska("Firma sa ovim PIB-om nije nađena u registru računa NBS. Unesi podatke ručno.")
	}
	return f, nil
}
