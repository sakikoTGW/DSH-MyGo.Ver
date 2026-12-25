; Refuse a directory whose existing ancestors include a reparse point (a
; junction could redirect deletes). GetFullPathName only resolves existing
; paths, so a brand-new install directory is walked as string prefixes.
!macro IsOwnedDirectorySafe Prefix
Function ${Prefix}IsOwnedDirectorySafe
 Exch $0
 Push $1
 Push $2
 Push $3
 Push $4
 StrCpy $4 1
 StrLen $3 $0
 IntCmp $3 3 owned_directory_whole
 StrCpy $1 $0 3
 Call ${Prefix}CheckDirectoryChain
 StrCmp $4 0 owned_directory_result
 StrCpy $2 3
 owned_directory_prefix:
 IntCmp $2 $3 owned_directory_whole
 StrCpy $1 $0 1 $2
 StrCmp $1 "\" 0 owned_directory_prefix_next
 StrCpy $1 $0 $2
 Call ${Prefix}CheckDirectoryChain
 StrCmp $4 0 owned_directory_result
 owned_directory_prefix_next:
 IntOp $2 $2 + 1
 Goto owned_directory_prefix
 owned_directory_whole:
 StrCpy $1 $0
 Call ${Prefix}CheckDirectoryChain
 owned_directory_result:
 StrCpy $0 $4
 Pop $4
 Pop $3
 Pop $2
 Pop $1
 Exch $0
FunctionEnd

; One existing component is enough to refuse the chain; a missing component
; cannot be a reparse point, so the rest of the not-yet-created path is fine.
Function ${Prefix}CheckDirectoryChain
 Push $1
 Push $2
 System::Call 'kernel32::GetFileAttributesW(w r1) i.r2'
 IntCmp $2 -1 owned_directory_chain_done
 IntOp $2 $2 & 0x400
 IntCmp $2 0 owned_directory_chain_done owned_directory_chain_unsafe owned_directory_chain_unsafe
 owned_directory_chain_unsafe:
 StrCpy $4 0
 owned_directory_chain_done:
 Pop $2
 Pop $1
FunctionEnd
!macroend
!insertmacro IsOwnedDirectorySafe ""
!insertmacro IsOwnedDirectorySafe "un."

; Reject roots, protected directories and their ancestors before touching files
; or HKCU. Descendant app directories under LocalAppData/Programs remain valid.
!macro ValidateInstallDirectory Prefix
Function ${Prefix}ValidateInstallDirectory
 StrCpy $0 $INSTDIR
 ; Only fully qualified local drive paths are supported (no UNC/device aliases).
 StrCpy $1 $0 1 1
 StrCmp $1 ":" 0 invalid_directory
 StrCpy $1 $0 1 2
 StrCmp $1 "\" 0 invalid_directory
 ; A fresh install directory does not exist yet, and GetFullPathName only
 ; resolves existing paths; keep the literal absolute path in that case.
 ClearErrors
 GetFullPathName $1 "$0"
 IfErrors 0 +2
  StrCpy $1 $0
 StrCpy $0 $1
 trim_directory:
 StrLen $1 $0
 IntCmp $1 3 invalid_directory invalid_directory
 StrCpy $1 $0 1 -1
 StrCmp $1 "\" 0 directory_trimmed
 StrCpy $0 $0 -1
 Goto trim_directory
 directory_trimmed:
 ; Reject Win32 trailing-dot/space aliases before comparing protected paths.
 StrCpy $4 3
 StrCpy $5 ""
 directory_component_loop:
 StrCpy $1 $0 1 $4
 StrCmp $1 "" directory_component_end
 StrCmp $1 "\" 0 directory_component_next
 StrCmp $5 "." invalid_directory
 StrCmp $5 " " invalid_directory
 directory_component_next:
 StrCpy $5 $1
 IntOp $4 $4 + 1
 Goto directory_component_loop
 directory_component_end:
 StrCmp $5 "." invalid_directory
 StrCmp $5 " " invalid_directory
 Push $0
 Call ${Prefix}IsOwnedDirectorySafe
 Pop $1
 StrCmp $1 "1" 0 invalid_directory
 ; All of Windows is protected, including System32 and other descendants.
 GetFullPathName $1 "$WINDIR"
 StrCpy $1 "$1\"
 StrLen $2 $1
 StrCpy $3 "$0\" $2
 StrCmp $3 $1 invalid_directory
 ; Compare separator-terminated paths, so C:\App does not match C:\Apple.
 StrCpy $2 "$0\"
 StrLen $3 $2
 ReadEnvStr $1 "ProgramW6432"
 Push $1
 ReadEnvStr $1 "ProgramFiles(x86)"
 Push $1
 ReadEnvStr $1 "ProgramData"
 Push $1
 Push "$WINDIR"
 Push "$PROGRAMFILES"
 Push "$COMMONFILES"
 Push "$PROFILE"
 Push "$LOCALAPPDATA"
 Push "$LOCALAPPDATA\Programs"
 Push "$APPDATA"
 Push "$DESKTOP"
 Push "$DOCUMENTS"
 Push "$SMPROGRAMS"
 Push "$TEMP"
 StrCpy $4 14
 protected_directory_loop:
 Pop $1
 StrCmp $1 "" next_protected_directory
 GetFullPathName $1 "$1"
 StrCpy $1 "$1\"
 StrCpy $5 $1 $3
 StrCmp $5 $2 invalid_directory
 next_protected_directory:
 IntOp $4 $4 - 1
 IntCmp $4 0 directory_valid protected_directory_loop protected_directory_loop
 directory_valid:
 StrCpy $INSTDIR $0
 Return
 invalid_directory:
 DetailPrint "Unsafe installation directory. Stage: $InstallStep. Target: $INSTDIR"
 IfSilent directory_abort
 MessageBox MB_OK|MB_ICONSTOP "Unsafe installation directory. Stage: $InstallStep. Target: $INSTDIR"
 directory_abort:
 SetErrorLevel 3
 Quit
FunctionEnd
!macroend
!insertmacro ValidateInstallDirectory ""
!insertmacro ValidateInstallDirectory "un."
