$ErrorActionPreference='Stop'
$env:RTL_VECTORS=(Resolve-Path work).Path
Copy-Item rtl/*.mem work/
Push-Location sw
go test -count=1 -run TestRTL -v .
if($LASTEXITCODE){throw "Generating RDS test vectors failed"}
Pop-Location
Push-Location work
python ../tests/compile.py multiplex rds.cpp
if($LASTEXITCODE){throw "Verilator build failed"}
./multiplex.exe
if($LASTEXITCODE){throw "Verilator run failed"}
Pop-Location
Push-Location sw
go test -count=1 -run TestRTL -v .
if($LASTEXITCODE){throw "RDS check failed"}
Pop-Location
