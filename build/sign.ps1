# PowerShell 7, Windows user signing key. Only the public part is embedded on the receiver.
param([switch]$Init,[switch]$FullSystem,[String]$Binary='work/fmscope',[String]$Package='')
$ErrorActionPreference='Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)
$name='LibreFMscope-App-Denis-01'
$public=Join-Path $PWD 'sw/update.pub'
if (-not [System.Security.Cryptography.CngKey]::Exists($name)) {
  if (-not $Init -or (Test-Path -LiteralPath $public)){throw 'Original user signing key is not available'}
  $params=[System.Security.Cryptography.CngKeyCreationParameters]::new()
  $params.ExportPolicy=[System.Security.Cryptography.CngExportPolicies]::None
  $params.KeyUsage=[System.Security.Cryptography.CngKeyUsages]::Signing
  $key=[System.Security.Cryptography.CngKey]::Create([System.Security.Cryptography.CngAlgorithm]::ECDsaP256,$name,$params)
} else {
  $key=[System.Security.Cryptography.CngKey]::Open($name)
}
$signer=[System.Security.Cryptography.ECDsaCng]::new($key)
try {
  $bytes=$signer.ExportSubjectPublicKeyInfo()
  if($Init -and -not (Test-Path -LiteralPath $public)){[IO.File]::WriteAllBytes($public,$bytes)}
  if([Convert]::ToBase64String($bytes) -ne [Convert]::ToBase64String([IO.File]::ReadAllBytes($public))){throw 'Different public key in source'}
  if($Init){Write-Output 'Signing available. Public key matches project.';return}
  $code=Get-Content -LiteralPath 'sw/update.go' -Raw
  if ($code -notmatch 'const appRevision\s*=\s*(\d+)'){throw 'App revision is missing'}
  $ver=[int]$Matches[1]
  $buf=[IO.MemoryStream]::new()
  $magic=if($FullSystem){'FMSCOPE2'}else{'FMSCOPE1'}
  $buf.Write([Text.Encoding]::ASCII.GetBytes($magic))
  $buf.Write([BitConverter]::GetBytes($ver))
  if($FullSystem){
    if(!$Package){$Package='work/LibreFMscope.fms'}
    $files='system.dtb','devicetree.dtb','uImage','uEnv.txt','uramdisk.image.gz','boot.bin'
    $manifest=Get-Content 'reports/sd.sha256'
    $buf.Write([Text.Encoding]::ASCII.GetBytes('LIBRE-R5-Z020-V1'))
    foreach($file in $files){
      $hash=(Get-FileHash -LiteralPath "sd/$file").Hash
      if($manifest -notcontains "$hash  $file"){throw "Check manifest for $file"}
      $buf.Write([BitConverter]::GetBytes([uint32](Get-Item -LiteralPath "sd/$file").Length))
    }
    foreach($file in $files){$buf.Write([IO.File]::ReadAllBytes((Resolve-Path -LiteralPath "sd/$file")))}
    if($buf.Length+64 -gt 64MB){throw 'System exceeds 64 MiB'}
  }else{
    if(!$Package){$Package='work/LibreFMscope.fmu'}
    $app=[IO.File]::ReadAllBytes((Resolve-Path -LiteralPath $Binary))
    if([Text.Encoding]::ASCII.GetString($app,1,3) -ne 'ELF' -or $app[18] -ne 40){throw 'Expected ARM ELF'}
    $buf.Write($app)
  }
  $signature=$signer.SignData($buf.ToArray(),[System.Security.Cryptography.HashAlgorithmName]::SHA256,[System.Security.Cryptography.DSASignatureFormat]::IeeeP1363FixedFieldConcatenation)
  $buf.Write($signature)
  [IO.File]::WriteAllBytes([IO.Path]::GetFullPath($Package,$PWD.Path),$buf.ToArray())
  Write-Output "Signed revision $ver"
} finally { $signer.Dispose(); $key.Dispose() }

