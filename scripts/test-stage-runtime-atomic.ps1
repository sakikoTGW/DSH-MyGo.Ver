#requires -Version 5.1
$ErrorActionPreference='Stop'
Set-StrictMode -Version 2.0
$root=Split-Path -Parent $PSScriptRoot
$work=Join-Path ([IO.Path]::GetTempPath()) ('mygo-stage-runtime-test-'+[guid]::NewGuid().ToString('N'))
$runtimeSource=Join-Path $work 'runtime-source'
$nodeSource=Join-Path $work 'node-source'
$destination=Join-Path $work 'published-runtime'
$stageScript=Join-Path $PSScriptRoot 'stage-runtime.ps1'
$savedPrimary=$env:DSH_PRIMARY_RUNTIME
function Assert-PrimaryStageFailure {
 param([string]$Expected)
 $failure=''
 $output=Join-Path $work 'retry'
 try { & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $output | Out-Null }
 catch { $failure=$_.Exception.Message }
 if ($failure -notlike "*$Expected*") { throw "Expected staging to fail with '$Expected', got '$failure'." }
 if ((Test-Path -LiteralPath $output) -or (Get-ChildItem -LiteralPath $work -Filter '.stage-runtime-*')) {
  throw 'A failed primary runtime stage left published or private files behind.'
 }
}
try {
 Remove-Item Env:DSH_PRIMARY_RUNTIME -ErrorAction SilentlyContinue
 New-Item -ItemType Directory -Path (Join-Path $runtimeSource 'node_modules/@deepseek-ai/dsh/lib') -Force | Out-Null
 New-Item -ItemType Directory -Path (Join-Path $nodeSource 'node_modules/npm/bin') -Force | Out-Null
 [IO.File]::WriteAllText((Join-Path $runtimeSource 'package.json'),'{}',[Text.UTF8Encoding]::new($false))
 [IO.File]::WriteAllText((Join-Path $runtimeSource 'node_modules/@deepseek-ai/dsh/lib/profile-boot.js'),'',[Text.UTF8Encoding]::new($false))
 [IO.File]::WriteAllText((Join-Path $nodeSource 'node_modules/npm/bin/npm-cli.js'),'',[Text.UTF8Encoding]::new($false))
 $node=New-Object byte[] 80
 $node[0]=0x4d; $node[1]=0x5a
 $node[0x3c]=64
 $node[64]=0x50; $node[65]=0x45
 $node[68]=0x64; $node[69]=0x86
 [IO.File]::WriteAllBytes((Join-Path $nodeSource 'node.exe'),$node)

 # The required boot file and outer manifest let staging create/copy its full
 # output before the missing DSH package manifest triggers a late failure.
 $failed=$false
 try {
  & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $destination -Target 'windows-amd64' | Out-Null
 } catch { $failed=$true }
 if (-not $failed) { throw 'The deliberately incomplete runtime unexpectedly staged successfully.' }
 if (Test-Path -LiteralPath $destination) { throw 'A failed stage left a partial final destination behind.' }
 if (Get-ChildItem -LiteralPath $work -Filter '.stage-runtime-*' -ErrorAction SilentlyContinue) { throw 'A failed stage left its private staging directory behind.' }

 [IO.File]::WriteAllText((Join-Path $runtimeSource 'node_modules/@deepseek-ai/dsh/package.json'),'{"version":"0.2.3"}',[Text.UTF8Encoding]::new($false))
 & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $destination -Target 'windows-amd64' | Out-Null
 $metadata=Get-Content -LiteralPath (Join-Path $destination 'mygo-runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
 if ($metadata.runtimeVersion -ne '0.2.3' -or $metadata.target -ne 'windows-amd64') { throw 'The successful stage has incorrect runtime metadata.' }
 if (Test-Path -LiteralPath (Join-Path $destination 'primary-runtime')) { throw 'An absent primary runtime was invented.' }
 $noticePath=Join-Path $destination 'THIRD-PARTY-NOTICES.txt'
 $licensePath=Join-Path $destination 'THIRD-PARTY-LICENSES.json'
 $notices=[IO.File]::ReadAllText($noticePath)
 $licenses=[IO.File]::ReadAllText($licensePath) | ConvertFrom-Json
 $inventory=[IO.File]::ReadAllText((Join-Path $root 'licenses/genui-vendors.json')) | ConvertFrom-Json
 if (@($licenses.components).Count -ne @($inventory.components).Count -or $licenses.notice.sha256 -ne (Get-FileHash -LiteralPath $noticePath -Algorithm SHA256).Hash.ToLowerInvariant()) { throw 'Runtime omitted or changed the required GenUI license inventory.' }
 foreach ($component in $inventory.components) {
  foreach ($relative in $component.notices) {
   $original=[IO.File]::ReadAllText((Join-Path $root $relative)).Replace("`r`n","`n").TrimEnd()
   if (-not $notices.Contains($original)) { throw "Runtime did not distribute original license text: $relative" }
  }
 }
 # A missing notice must fail before producing companion files, independent of
 # a developer's temporary npm tree. Do not rename real source license files.
 $fixture=Join-Path $work 'license-source'
 New-Item -ItemType Directory -Path (Join-Path $fixture 'licenses'),(Join-Path $fixture 'vendor') -Force | Out-Null
 [IO.File]::WriteAllText((Join-Path $fixture 'vendor/engine.js'),'fixture',[Text.UTF8Encoding]::new($false))
 [IO.File]::WriteAllText((Join-Path $fixture 'licenses/genui-vendors.json'),'{"schemaVersion":1,"scope":"test","components":[{"id":"engine","name":"Engine","version":"1","license":"MIT","sources":["https://example.com"],"assets":["vendor/engine.js"],"notices":["vendor/MISSING-LICENSE.txt"]}]}',[Text.UTF8Encoding]::new($false))
 $missingOutput=Join-Path $work 'missing-license-output'
 $failure=''
 try { & (Join-Path $PSScriptRoot 'stage-genui-licenses.ps1') -SourceRoot $fixture -Destination $missingOutput | Out-Null } catch { $failure=$_.Exception.Message }
 if ($failure -notlike '*Missing vendored asset/license*' -or (Test-Path -LiteralPath $missingOutput)) { throw 'Missing license did not prevent staging output.' }

 $primary=Join-Path $runtimeSource 'primary-runtime'
 $manifest=Join-Path $primary 'runtime.json'
 foreach ($entry in @('python/Lib/site-packages','node/bin','node/node_modules','pnpm/bin')) {
  New-Item -ItemType Directory -Path (Join-Path $primary "dependencies/$entry") -Force | Out-Null
 }
 [IO.File]::WriteAllBytes((Join-Path $primary 'dependencies/python/python.exe'),$node)
 [IO.File]::WriteAllBytes((Join-Path $primary 'dependencies/node/bin/node.exe'),$node)
 $valid='{"desktopVersion":"0.3.0-rc.3","platform":"win32","arch":"x64","python":"3.12.14","node":"24.22.3","pnpm":"11.28.5","pythonPackages":{}}'
 Assert-PrimaryStageFailure 'Missing primary runtime manifest'
 [IO.File]::WriteAllText($manifest,$valid.Replace('x64','arm64'))
 Assert-PrimaryStageFailure 'win32/x64'
 [IO.File]::WriteAllText($manifest,$valid.Replace('win32','darwin'))
 Assert-PrimaryStageFailure 'win32/x64'
 [IO.File]::WriteAllText($manifest,$valid.Replace('24.22.3','bogus'))
 Assert-PrimaryStageFailure 'node version'
 [IO.File]::WriteAllText($manifest,$valid)
 $wrongArchitecture=$node.Clone()
 $wrongArchitecture[68]=0x64; $wrongArchitecture[69]=0xaa
 [IO.File]::WriteAllBytes((Join-Path $primary 'dependencies/node/bin/node.exe'),$wrongArchitecture)
 Assert-PrimaryStageFailure 'Windows x64 primary runtime executable'
 [IO.File]::WriteAllBytes((Join-Path $primary 'dependencies/node/bin/node.exe'),$node)
 Assert-PrimaryStageFailure 'pnpm.mjs'
 $pnpm='dependencies/pnpm/bin/pnpm.mjs'
 [IO.File]::WriteAllText((Join-Path $primary $pnpm),'local fixture')
 $env:DSH_PRIMARY_RUNTIME='relative-runtime'
 Assert-PrimaryStageFailure 'absolute Windows path'
 Remove-Item Env:DSH_PRIMARY_RUNTIME
 $retry=Join-Path $work 'retry'
 & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $retry | Out-Null
 $included=Join-Path $retry 'primary-runtime'
 if ([IO.File]::ReadAllText((Join-Path $included $pnpm)) -ne 'local fixture' -or
     [IO.File]::ReadAllText((Join-Path $included 'runtime.json')) -cne $valid) { throw 'Primary runtime layout or contents changed.' }

 # Explicit source overrides an invalid bundled copy. A bad override must
 # fail instead of silently falling back to an otherwise usable bundle.
 [IO.File]::WriteAllText($manifest,'{}')
 $env:DSH_PRIMARY_RUNTIME=$included
 $overridden=Join-Path $work 'overridden'
 & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $overridden | Out-Null
 if (-not (Test-Path -LiteralPath (Join-Path $overridden "primary-runtime/$pnpm") -PathType Leaf)) { throw 'Explicit source was ignored.' }
 $omitted=Join-Path $work 'opt-out'
 & $stageScript -RuntimeSource $runtimeSource -NodeSource $nodeSource -Destination $omitted -PrimaryRuntimeSource '' | Out-Null
 if (Test-Path -LiteralPath (Join-Path $omitted 'primary-runtime')) { throw 'Empty override did not opt out.' }
 Write-Output 'PASS: atomic runtime retry, GenUI licenses, bundled and explicit Windows primary runtime, invalid payload rejection and opt-out'
} finally {
 $env:DSH_PRIMARY_RUNTIME=$savedPrimary
 if (Test-Path -LiteralPath $work) { Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue }
}
