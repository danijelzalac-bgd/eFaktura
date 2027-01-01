package main

// obracun.go - racunanje stavki i PDV-a, kontrolni brojevi.

import (
	"math/big"
	"sort"
	"strings"
)

var kategorije = map[string]int64{"S20": 20, "S10": 10, "AE20": 0, "AE10": 0, "Z": 0, "E": 0, "O": 0, "OE": 0, "SS": 0, "R": 0, "N": 0}

type stavka struct {
	ID        int64  `json:"id"`
	ArtikalID *int64 `json:"artikal_id"`
	Naziv     string `json:"naziv"`
	JM        string `json:"jm"`
	Kol       int64  `json:"kol"`
	Cena      int64  `json:"cena"`
	Rabat     int64  `json:"rabat"`
	Kat       string `json:"kat"`
	Razlog    string `json:"razlog"`
	Osnovica  int64  `json:"osnovica"`
	Fiks      bool   `json:"fiks"` // osnovica preuzeta iz e-fakture, ne racuna se ponovo
}

type grupa struct {
	Kat      string `json:"kat"`
	Razlog   string `json:"razlog"`
	Osnovica int64  `json:"osnovica"`
	PDV      int64  `json:"pdv"`
}

type zbir struct {
	Osnovica int64   `json:"osnovica"`
	PDV      int64   `json:"pdv"`
	Ukupno   int64   `json:"ukupno"`
	Grupe    []grupa `json:"grupe"`
	Stavke   []int64 `json:"stavke"`
}

// podeli deli i zaokruzuje na najblizi ceo broj, polovinu dalje od nule
func podeli(a *big.Int, b int64) int64 {
	neg := a.Sign() < 0
	x := new(big.Int).Abs(a)
	x.Add(x, big.NewInt(b/2))
	x.Quo(x, big.NewInt(b))
	if neg {
		return -x.Int64()
	}
	return x.Int64()
}
func puta(x ...int64) *big.Int {
	r := big.NewInt(1)
	for _, v := range x {
		r.Mul(r, big.NewInt(v))
	}
	return r
}

func (s *stavka) bruto() int64 { return podeli(puta(s.Kol, s.Cena), 100000) }
func (s *stavka) racunaj() {
	if !s.Fiks {
		s.Osnovica = podeli(puta(s.Kol, s.Cena, 10000-s.Rabat), 1000000000)
	}
}

// saberi racuna PDV na zbir osnovica po grupi (kao sto trazi EN 16931), ne po stavci
func saberi(st []stavka, fix20, fix10 *int64) zbir {
	z := zbir{Grupe: []grupa{}, Stavke: []int64{}}
	m := map[[2]string]*grupa{}
	for i := range st {
		s := &st[i]
		s.racunaj()
		r := s.Razlog
		if strings.HasPrefix(s.Kat, "S1") || strings.HasPrefix(s.Kat, "S2") {
			r = ""
		}
		k := [2]string{s.Kat, r}
		if m[k] == nil {
			m[k] = &grupa{Kat: s.Kat, Razlog: r}
		}
		m[k].Osnovica += s.Osnovica
		z.Osnovica += s.Osnovica
		z.Stavke = append(z.Stavke, s.Osnovica)
	}
	for _, g := range m {
		g.PDV = podeli(puta(g.Osnovica, kategorije[g.Kat]), 100)
		if g.Kat == "S20" && fix20 != nil {
			g.PDV = *fix20
		}
		if g.Kat == "S10" && fix10 != nil {
			g.PDV = *fix10
		}
		z.PDV += g.PDV
		z.Grupe = append(z.Grupe, *g)
	}
	sort.Slice(z.Grupe, func(i, j int) bool {
		a, b := z.Grupe[i], z.Grupe[j]
		return a.Kat+a.Razlog > b.Kat+b.Razlog
	})
	z.Ukupno = z.Osnovica + z.PDV
	return z
}

func cifre(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// PIB: 9 cifara, kontrolna po ISO 7064 MOD 11,10
func pibOK(p string) bool {
	if len(p) != 9 || cifre(p) != p {
		return false
	}
	s := 10
	for i := 0; i < 8; i++ {
		s = (s + int(p[i]-'0')) % 10
		if s == 0 {
			s = 10
		}
		s = s * 2 % 11
	}
	return (11-s)%10 == int(p[8]-'0')
}

func mod97(s string) int64 {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return -1
	}
	return new(big.Int).Mod(n, big.NewInt(97)).Int64()
}

// racun18 pretvara 160-123-45 u 18 cifara; "" ako kontrolni broj nije ispravan
func racun18(r string) string {
	d := strings.Split(strings.ReplaceAll(strings.TrimSpace(r), " ", ""), "-")
	x := ""
	if len(d) == 3 && len(d[0]) == 3 && len(d[1]) > 0 && len(d[1]) <= 13 && len(d[2]) == 2 {
		x = d[0] + strings.Repeat("0", 13-len(d[1])) + d[1] + d[2]
	} else if len(d) == 1 {
		x = d[0]
	}
	if len(x) != 18 || cifre(x) != x || mod97(x) != 1 {
		return ""
	}
	return x
}

// pozivNaBroj po modelu 97: kontrolni broj ispred cifara
func pozivNaBroj(c string) string {
	if c == "" {
		return ""
	}
	k := 98 - mod97(c+"00")
	return string([]byte{byte('0' + k/10), byte('0' + k%10)}) + c
}
