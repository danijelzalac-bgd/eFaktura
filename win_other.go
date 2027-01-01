//go:build !windows

package main

// Samo za razvoj i testove van Windows-a: kljuc se NE sifruje.

import (
	"fmt"
	"os/exec"
)

var pdfDodatno = []string{"--no-sandbox"}

func sakrij(*exec.Cmd) {}
func nadjiPregledac() string {
	p, _ := exec.LookPath("google-chrome")
	return p
}

func prozorcic(t string)                 { fmt.Println(t) }
func otvoriProzor(url string) bool       { fmt.Println(url); return false }
func zakljucaj(s string) (string, error) { return s, nil }
func otkljucaj(s string) (string, error) { return s, nil }
