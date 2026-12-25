param(
 [string] $Go='go',
 [ValidateSet('arm64','amd64')][string] $Arch='arm64',
 [string] $Version='dev',
 [string] $RuntimeSource=$env:DSH_MYGO_PACKAGE_RUNTIME,
 [string] $NodeSource=$env:DSH_MYGO_PACKAGE_NODE,
 [string] $UpdateURL=$env:DSH_MYGO_APP_UPDATE_URL,
 [string] $OutputDir='',
 [string] $SignIdentity='',
 [string] $NotaryProfile='',
 [switch] $ShellOnly
)
$ErrorActionPreference='Stop'
$root=Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $root
try {
 if ($env:OS -eq 'Windows_NT') { . (Join-Path $root 'ops/go-env.ps1') }
 $env:GOCACHE=Join-Path $root '.cache/go-build'
 if ($Version -notmatch '^[0-9A-Za-z][0-9A-Za-z.+-]*$') { throw 'Invalid Version.' }
 if ($UpdateURL -match '[\s"'']') { throw 'Invalid UpdateURL.' }
 if (($SignIdentity -or $NotaryProfile) -and -not $IsMacOS) { throw 'Signing and notarization require a macOS host; omit these arguments to cross-package unsigned.' }
 if (-not $ShellOnly -and (-not $RuntimeSource -or -not $NodeSource)) { throw 'A complete app requires target-matching -RuntimeSource and -NodeSource; -ShellOnly explicitly creates only the shell.' }
 if ($OutputDir -eq '') { $OutputDir=Join-Path $root "dist/macos-$Arch-$Version" }
 $OutputDir=[IO.Path]::GetFullPath($OutputDir)
 $app=Join-Path $OutputDir 'DSH-MyGo.app'
 if (Test-Path -LiteralPath $app) { throw "Use a fresh OutputDir: $app" }
 $macos=Join-Path $app 'Contents/MacOS'
 $resources=Join-Path $app 'Contents/Resources'
 New-Item -ItemType Directory -Path $macos,$resources -Force | Out-Null
 $env:GOOS='darwin'; $env:GOARCH=$Arch; $env:CGO_ENABLED='0'
 & $Go build -trimpath -ldflags "-s -w -X dsh-mygo/internal/app.appVersion=$Version -X dsh-mygo/internal/app.defaultAppUpdateURL=$UpdateURL -X github.com/egoist/mygo.production=1" -o (Join-Path $macos 'DSH-MyGo') ./cmd/dsh-mygo
 if ($LASTEXITCODE -ne 0) { throw "macOS build failed: $LASTEXITCODE" }
 & (Join-Path $PSScriptRoot 'stage-genui-licenses.ps1') -Destination $resources | Out-Null
 if (-not $ShellOnly) {
  $nativeManifest=Get-Content -LiteralPath (Join-Path $root 'third_party/mygo/plugins/terminal/mygo-plugin.json') -Raw | ConvertFrom-Json
  $native=$nativeManifest.libraries[0].files."darwin-$Arch"
  $nativeDir=Join-Path $root ('.cache/native-libraries/'+$native.sha256)
  New-Item -ItemType Directory -Path $nativeDir -Force | Out-Null
  $nativeFile=Join-Path $nativeDir $native.name
  if (-not (Test-Path -LiteralPath $nativeFile) -or (Get-FileHash -LiteralPath $nativeFile -Algorithm SHA256).Hash.ToLowerInvariant() -ne $native.sha256) {
   $download=$nativeFile+'.download-'+$PID
   $hostNode=Get-Command node.exe,node -ErrorAction SilentlyContinue | Select-Object -First 1
   $curl=Get-Command curl.exe,curl -ErrorAction SilentlyContinue | Select-Object -First 1
   if($hostNode){
    $proxyBefore=$env:HTTPS_PROXY
    try {
     if(-not $env:HTTPS_PROXY){$proxy=[Net.WebRequest]::DefaultWebProxy.GetProxy([uri]$native.url);if($proxy.Host -ne ([uri]$native.url).Host){$env:HTTPS_PROXY=$proxy.AbsoluteUri}}
     & $hostNode.Source --use-env-proxy --input-type=module -e 'import{writeFileSync}from"node:fs";const r=await fetch(process.argv[1]);if(!r.ok)throw Error("HTTP "+r.status);writeFileSync(process.argv[2],Buffer.from(await r.arrayBuffer()))' $native.url $download
     if($LASTEXITCODE -ne 0){throw "Native library download failed: $LASTEXITCODE"}
    }finally{$env:HTTPS_PROXY=$proxyBefore}
   }elseif ($curl) { & $curl.Source --fail --location --retry 2 --output $download $native.url; if ($LASTEXITCODE -ne 0) { throw "Native library download failed: $LASTEXITCODE" } } else { Invoke-WebRequest -UseBasicParsing -Uri $native.url -OutFile $download }
   if ((Get-FileHash -LiteralPath $download -Algorithm SHA256).Hash.ToLowerInvariant() -ne $native.sha256) { throw 'Terminal library SHA-256 mismatch.' }
   Move-Item -LiteralPath $download -Destination $nativeFile -Force
  }
  Copy-Item -LiteralPath $nativeFile -Destination $resources
  & (Join-Path $root 'scripts/stage-runtime.ps1') -RuntimeSource $RuntimeSource -NodeSource $NodeSource -Destination (Join-Path $resources 'runtime') -Target "darwin-$Arch"
  if ($env:OS -ne 'Windows_NT') {
   Get-ChildItem -LiteralPath $app -Recurse -File | Where-Object { $_.Extension -eq '' -or $_.Extension -eq '.sh' } | ForEach-Object { & chmod +x $_.FullName; if ($LASTEXITCODE -ne 0) { throw "chmod failed: $($_.FullName)" } }
  }
 }
 $bundleVersion=if ($Version -match '^(\d+\.\d+\.\d+)') {$Matches[1]} else {'0.0.0'}
 $plist=@"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>DSH-MyGo</string>
<key>CFBundleIdentifier</key><string>com.dsh.mygo</string>
<key>CFBundleVersion</key><string>$bundleVersion</string>
<key>CFBundleShortVersionString</key><string>$bundleVersion</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleExecutable</key><string>DSH-MyGo</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSMicrophoneUsageDescription</key><string>DSH-MyGo uses the microphone when you start voice input.</string>
<key>CFBundleURLTypes</key><array><dict><key>CFBundleURLName</key><string>com.dsh.mygo.url</string><key>CFBundleURLSchemes</key><array><string>dsh-mygo</string></array></dict></array>
</dict></plist>
"@
 [IO.File]::WriteAllText((Join-Path $app 'Contents/Info.plist'),$plist,[Text.UTF8Encoding]::new($false))
 Copy-Item -LiteralPath (Join-Path $root 'assets/official/AppIcon.icns') -Destination $resources
 if ($IsMacOS -and $SignIdentity) {
  $entitlements=Join-Path $OutputDir 'node-entitlements.plist'
  [IO.File]::WriteAllText($entitlements,'<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>com.apple.security.cs.allow-jit</key><true/></dict></plist>',[Text.UTF8Encoding]::new($false))
  if (-not $ShellOnly) { Get-ChildItem -LiteralPath (Join-Path $resources 'runtime') -Recurse -File | Where-Object { $_.Extension -in @('.node','.dylib') -or $_.Name -eq 'node' } | ForEach-Object {
   if ($_.Name -eq 'node') { & codesign --force --options runtime --entitlements $entitlements --sign $SignIdentity $_.FullName } else { & codesign --force --options runtime --sign $SignIdentity $_.FullName }
   if ($LASTEXITCODE -ne 0) { throw "Nested signing failed: $($_.FullName)" }
  } }
  if (-not $ShellOnly) {
   & codesign --force --options runtime --sign $SignIdentity (Join-Path $resources "libghostty-vt.dylib")
   if ($LASTEXITCODE -ne 0) { throw "Terminal library signing failed." }
  }
  & codesign --force --options runtime --sign $SignIdentity $app
  if ($LASTEXITCODE -ne 0) { throw 'App signing failed.' }
  & codesign --verify --deep --strict $app
  if ($LASTEXITCODE -ne 0) { throw 'Signature verification failed.' }
 }
 if ($IsMacOS -and $NotaryProfile) {
  if (-not $SignIdentity) { throw 'Notarization requires -SignIdentity.' }
  $zip=Join-Path $OutputDir 'DSH-MyGo-notary.zip'
  & ditto -c -k --keepParent $app $zip
  if ($LASTEXITCODE -ne 0) { throw 'Archive failed.' }
  & xcrun notarytool submit $zip --keychain-profile $NotaryProfile --wait
  if ($LASTEXITCODE -ne 0) { throw 'Notarization failed.' }
  & xcrun stapler staple $app
  if ($LASTEXITCODE -ne 0) { throw 'Stapling failed.' }
 }
 $archivePath=''
 $archiveHash=''
 if (-not $ShellOnly) {
  $archivePath=Join-Path $OutputDir 'DSH-MyGo.zip'
  & (Join-Path $PSScriptRoot 'build-bundle.ps1') -PayloadRoot $app -Destination $archivePath -Version $Version -Target "darwin-$Arch" | Out-Host
  $archiveHash=(Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
 }
 $audit=@{product='DSH-MyGo';version=$Version;arch=$Arch;runtimeIncluded=(-not $ShellOnly);signed=[bool]$SignIdentity;notarized=[bool]$NotaryProfile;nativeExecutionVerified=$false;archive=$archivePath;archiveSHA256=$archiveHash}
 $audit | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $OutputDir 'build-audit.json') -Encoding UTF8
 Get-Item -LiteralPath $app | Select-Object FullName
} finally { Pop-Location }
