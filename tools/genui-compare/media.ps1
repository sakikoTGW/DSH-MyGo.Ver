$ErrorActionPreference = 'Stop'
$dest = Join-Path $PSScriptRoot '..\..\.tmp\genui-catalog\assets'
New-Item -ItemType Directory -Force $dest | Out-Null
$font = 'C\:/Windows/Fonts/segoeui.ttf'
& ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'color=c=0x193852:s=480x260' -vf "drawbox=x=270:y=0:w=210:h=260:c=0x2c6b8e:t=fill,drawbox=x=310:y=52:w=112:h=112:c=0xaed9df:t=fill,drawtext=fontfile='$font':text='MOUNTAIN':fontsize=30:fontcolor=white:x=24:y=164,drawtext=fontfile='$font':text='Field notes - 01':fontsize=16:fontcolor=0xd4e9ed:x=26:y=208" -frames:v 1 (Join-Path $dest 'cover-a.png')
if ($LASTEXITCODE) { throw 'cover-a generation failed' }
& ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'color=c=0x9e503b:s=480x260' -vf "drawbox=x=270:y=0:w=210:h=260:c=0xd59863:t=fill,drawbox=x=310:y=52:w=112:h=112:c=0xf2d5a0:t=fill,drawtext=fontfile='$font':text='COASTLINE':fontsize=30:fontcolor=white:x=24:y=164,drawtext=fontfile='$font':text='Field notes - 02':fontsize=16:fontcolor=0xffe8d1:x=26:y=208" -frames:v 1 (Join-Path $dest 'cover-b.png')
if ($LASTEXITCODE) { throw 'cover-b generation failed' }
& ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'sine=frequency=440:duration=3:sample_rate=44100' -filter:a 'volume=0.12,afade=t=in:d=0.1,afade=t=out:st=2.8:d=0.2' (Join-Path $dest 'sample.wav')
if ($LASTEXITCODE) { throw 'WAV generation failed' }
& ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'testsrc2=size=480x260:rate=24:duration=3' -f lavfi -i 'sine=frequency=660:duration=3:sample_rate=44100' -filter:a 'volume=0.08' -c:v libx264 -pix_fmt yuv420p -preset fast -crf 24 -c:a aac -movflags +faststart -shortest (Join-Path $dest 'sample.mp4')
if ($LASTEXITCODE) { throw 'MP4 generation failed' }
Get-ChildItem $dest | Select-Object Name,Length
