# Pravi eFaktura.exe iz izvornog koda. Potrebno: Go 1.25 ili noviji  (winget install GoLang.Go)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
# u radnom folderu exe ide jedan nivo iznad, a u kloniranom repozitorijumu ostaje ovde
$cilj = if ((Split-Path $PSScriptRoot -Leaf) -eq 'izvorni-kod') { Split-Path $PSScriptRoot } else { $PSScriptRoot }
go test -short .
if ($LASTEXITCODE) { throw 'Testovi nisu prosli, exe nije napravljen.' }
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-s -w -H windowsgui' -o "$cilj\eFaktura.novi.exe" .
if ($LASTEXITCODE) { throw 'Kompajliranje nije uspelo.' }
if (Test-Path "$cilj\eFaktura.exe") { Move-Item -Force "$cilj\eFaktura.exe" "$cilj\eFaktura.stari.exe" }
Move-Item -Force "$cilj\eFaktura.novi.exe" "$cilj\eFaktura.exe"
Write-Host 'Gotovo: eFaktura.exe (prethodna verzija je eFaktura.stari.exe)'
