# Normalize only a built/deployed executable, never its parent directory or data.
# Workspace sandbox grants carry inherited Low labels; an app copied out of that
# build must run at the normal desktop user's integrity, not inherit that label.
function Set-MyGoExecutableIntegrity([string]$Path) {
    $executable = Get-Item -LiteralPath $Path -Force -ErrorAction Stop
    if ($executable.PSIsContainer -or $executable.Extension -ne '.exe' -or
        ($executable.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Expected a regular Windows executable: $Path"
    }
    $userSid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    & icacls.exe $executable.FullName /grant ('*' + $userSid + ':(F)') | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "Cannot grant the current build user control of $($executable.FullName)."
    }
    & icacls.exe $executable.FullName /setintegritylevel M | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "Cannot set normal desktop integrity on $($executable.FullName). The application was not started."
    }
}
