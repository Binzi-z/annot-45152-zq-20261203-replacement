# verify.ps1 — reproducible acceptance check for logreview (Windows PowerShell 5.1+)
# Usage: powershell -ExecutionPolicy Bypass -File scripts/verify.ps1
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..')
Set-Location $root

function Fail($msg) { Write-Host "FAIL: $msg" -ForegroundColor Red; exit 1 }

Write-Host '== gofmt ==' -ForegroundColor Cyan
$unformatted = & gofmt -l cmd internal schema
if ($LASTEXITCODE -ne 0) { Fail 'gofmt failed' }
if ($unformatted) { $unformatted; Fail 'unformatted files (run: gofmt -w cmd internal schema)' }

Write-Host '== go vet ==' -ForegroundColor Cyan
& go vet ./...
if ($LASTEXITCODE -ne 0) { Fail 'go vet' }

Write-Host '== go build ./... ==' -ForegroundColor Cyan
& go build ./...
if ($LASTEXITCODE -ne 0) { Fail 'go build' }

Write-Host '== go test -count=1 ./... ==' -ForegroundColor Cyan
& go test -count=1 ./...
if ($LASTEXITCODE -ne 0) { Fail 'go test' }

Write-Host '== build Windows exe ==' -ForegroundColor Cyan
New-Item -ItemType Directory -Force dist | Out-Null
& go build -o dist/logreview.exe ./cmd/logreview
if ($LASTEXITCODE -ne 0) { Fail 'build exe' }

Write-Host '== CLI verdict smoke (expected exit codes) ==' -ForegroundColor Cyan
$expect = @{
  'basic'                    = 0
  'divergence'               = 0
  'inconsistent-deprecation' = 2
  'inconsistent-combo'       = 2
  'violation'                = 1
  'missing-evidence'         = 3
  'tiny-all'                 = 0
  'scale'                    = 0
}
foreach ($name in ($expect.Keys | Sort-Object)) {
  $exe = Join-Path $root 'dist/logreview.exe'
  $case = Join-Path $root ("testdata/cases/{0}/case.json" -f $name)
  $null = & $exe check $case 2>$null
  $code = $LASTEXITCODE
  if ($code -ne $expect[$name]) { Fail ("{0}: exit {1}, want {2}" -f $name, $code, $expect[$name]) }
  Write-Host ("  {0,-28} exit={1} OK" -f $name, $code)
}

Write-Host '== equiv divergence (expect exit 1, first=evt-trace) ==' -ForegroundColor Cyan
$div = Join-Path $root 'testdata/cases/divergence/case.json'
$eqJson = & (Join-Path $root 'dist/logreview.exe') equiv $div 2>$null
if ($LASTEXITCODE -ne 1) { Fail 'equiv divergence should exit 1' }
$eq = $eqJson | ConvertFrom-Json
if ($eq.first_divergence.entry_id -ne 'evt-trace' -or $eq.release_scope.affected_release_ids -notcontains 'rel-2026-09') {
  Fail 'equiv first divergence / scope mismatch'
}
Write-Host '  first divergence evt-trace -> affected rel-2026-09 OK'

Write-Host '== delta scale (expect changed_proof_nodes=411) ==' -ForegroundColor Cyan
$scale = Join-Path $root 'testdata/cases/scale/case.json'
$dJson = & (Join-Path $root 'dist/logreview.exe') delta $scale --target entry:direct-07 2>$null
if ($LASTEXITCODE -ne 0) { Fail 'delta command failed' }
$d = $dJson | ConvertFrom-Json
if ($d.changed_proof_nodes -ne 411 -or $d.removed_nodes -ne 409 -or $d.fingerprint_changed -ne 2) {
  Fail ("delta metric mismatch: {0}" -f ($d | ConvertTo-Json -Compress))
}
Write-Host ("  changed_proof_nodes={0} (changed={1} removed={2} added={3}) OK" -f `
  $d.changed_proof_nodes, $d.fingerprint_changed, $d.removed_nodes, $d.added_nodes)

Write-Host '== frozen seed task/sample.json (expect exit 3 missing_evidence) ==' -ForegroundColor Cyan
$seed = Join-Path $root 'task/sample.json'
$null = & (Join-Path $root 'dist/logreview.exe') check $seed 2>$null
if ($LASTEXITCODE -ne 3) { Fail "seed exit $LASTEXITCODE, want 3" }
Write-Host '  seed classified missing_evidence OK'

Write-Host ''
Write-Host 'ALL ACCEPTANCE CHECKS PASSED' -ForegroundColor Green
