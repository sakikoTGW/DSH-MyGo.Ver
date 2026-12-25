; DSH-MyGo per-user installer. Runtime and Node are mandatory package content.
Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "nsDialogs.nsh"
!include "Win\COM.nsh"
!ifndef VERSION
 !define VERSION "dev"
!endif
!ifndef PAYLOAD_DIR
 !error "Build through scripts/build-installer.ps1 with a staged PAYLOAD_DIR"
!endif
!ifndef OUTPUT_FILE
 !error "OUTPUT_FILE is required"
!endif
!ifndef OWNED_FILES_INCLUDE
 !error "OWNED_FILES_INCLUDE is required; run scripts/generate-installer-owned-files.ps1 against the staged PAYLOAD_DIR first"
!endif
; Generated ahead of compilation. Never execute a generator from the compiler.
!include "${OWNED_FILES_INCLUDE}"
!ifmacrondef UninstallOwnedFiles
 !error "OWNED_FILES_INCLUDE must define UninstallOwnedFiles"
!endif
!if /FileExists "${PAYLOAD_DIR}\DSH-MyGo.exe"
!else
 !error "The packaged Go shell is missing"
!endif
!if /FileExists "${PAYLOAD_DIR}\runtime\node_modules\@deepseek-ai\dsh\lib\profile-boot.js"
!else
 !error "The packaged DSH runtime is missing"
!endif
!if /FileExists "${PAYLOAD_DIR}\runtime\node\bin\node.exe"
!else
 !error "The packaged Node runtime is missing"
!endif
Name "DSH-MyGo"
OutFile "${OUTPUT_FILE}"
InstallDir "$LOCALAPPDATA\Programs\DSH-MyGo"
InstallDirRegKey HKCU "Software\DSH-MyGo" "InstallDir"
RequestExecutionLevel user
SetCompressor zlib
!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
Page custom DesktopShortcutPageCreate DesktopShortcutPageLeave
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "French"
!insertmacro MUI_LANGUAGE "German"
!insertmacro MUI_LANGUAGE "Russian"
!insertmacro MUI_LANGUAGE "Portuguese"
LangString CloseRunningApp ${LANG_SIMPCHINESE} "请先从系统托盘退出 DSH-MyGo，再重试安装或卸载。"
LangString CloseRunningApp ${LANG_ENGLISH} "Quit DSH-MyGo from the system tray, then retry installation or removal."
LangString CloseRunningApp ${LANG_JAPANESE} "システムトレイから DSH-MyGo を終了して、もう一度実行してください。"
LangString CloseRunningApp ${LANG_SPANISH} "Salga de DSH-MyGo desde la bandeja del sistema y vuelva a intentarlo."
LangString CloseRunningApp ${LANG_FRENCH} "Quittez DSH-MyGo depuis la zone de notification, puis réessayez."
LangString CloseRunningApp ${LANG_GERMAN} "Beenden Sie DSH-MyGo im Infobereich und versuchen Sie es erneut."
LangString CloseRunningApp ${LANG_RUSSIAN} "Завершите DSH-MyGo через системный трей и повторите попытку."
LangString CloseRunningApp ${LANG_PORTUGUESE} "Saia do DSH-MyGo pela bandeja do sistema e tente novamente."

Var InstallStep
Var CreateDesktopShortcut
Var DesktopShortcutDialog
Var DesktopShortcutCheckbox
Var DshRepairFailed
LangString DesktopShortcutTitle ${LANG_SIMPCHINESE} "桌面快捷方式"
LangString DesktopShortcutTitle ${LANG_ENGLISH} "Desktop shortcut"
LangString DesktopShortcutTitle ${LANG_JAPANESE} "デスクトップ ショートカット"
LangString DesktopShortcutTitle ${LANG_SPANISH} "Acceso directo en el escritorio"
LangString DesktopShortcutTitle ${LANG_FRENCH} "Raccourci sur le Bureau"
LangString DesktopShortcutTitle ${LANG_GERMAN} "Desktopverknüpfung"
LangString DesktopShortcutTitle ${LANG_RUSSIAN} "Ярлык на рабочем столе"
LangString DesktopShortcutTitle ${LANG_PORTUGUESE} "Atalho na área de trabalho"
LangString DesktopShortcutDescription ${LANG_SIMPCHINESE} "选择是否在当前用户的桌面上创建 DSH-MyGo 快捷方式。"
LangString DesktopShortcutDescription ${LANG_ENGLISH} "Choose whether to create a DSH-MyGo shortcut on your desktop."
LangString DesktopShortcutDescription ${LANG_JAPANESE} "現在のユーザーのデスクトップに DSH-MyGo のショートカットを作成するか選択します。"
LangString DesktopShortcutDescription ${LANG_SPANISH} "Elija si desea crear un acceso directo a DSH-MyGo en su escritorio."
LangString DesktopShortcutDescription ${LANG_FRENCH} "Choisissez de créer un raccourci DSH-MyGo sur votre Bureau."
LangString DesktopShortcutDescription ${LANG_GERMAN} "Wählen Sie, ob eine DSH-MyGo-Verknüpfung auf Ihrem Desktop erstellt werden soll."
LangString DesktopShortcutDescription ${LANG_RUSSIAN} "Выберите, создавать ли ярлык DSH-MyGo на вашем рабочем столе."
LangString DesktopShortcutDescription ${LANG_PORTUGUESE} "Escolha se deseja criar um atalho do DSH-MyGo na sua área de trabalho."
LangString DesktopShortcutLabel ${LANG_SIMPCHINESE} "创建桌面快捷方式"
LangString DesktopShortcutLabel ${LANG_ENGLISH} "Create a desktop shortcut"
LangString DesktopShortcutLabel ${LANG_JAPANESE} "デスクトップにショートカットを作成する"
LangString DesktopShortcutLabel ${LANG_SPANISH} "Crear un acceso directo en el escritorio"
LangString DesktopShortcutLabel ${LANG_FRENCH} "Créer un raccourci sur le Bureau"
LangString DesktopShortcutLabel ${LANG_GERMAN} "Desktopverknüpfung erstellen"
LangString DesktopShortcutLabel ${LANG_RUSSIAN} "Создать ярлык на рабочем столе"
LangString DesktopShortcutLabel ${LANG_PORTUGUESE} "Criar um atalho na área de trabalho"
LangString InstallFailed ${LANG_SIMPCHINESE} "安装未完成。阶段：$InstallStep。目标：$INSTDIR。现有安装文件不会自动删除。"
LangString InstallFailed ${LANG_ENGLISH} "Installation could not finish. Stage: $InstallStep. Target: $INSTDIR. Existing installation files were kept."
LangString InstallFailed ${LANG_JAPANESE} "インストールできませんでした。段階: $InstallStep。保存先: $INSTDIR。既存のファイルは保持されます。"
LangString InstallFailed ${LANG_SPANISH} "Instalación incompleta. Etapa: $InstallStep. Destino: $INSTDIR. Se conservaron los archivos existentes."
LangString InstallFailed ${LANG_FRENCH} "Installation incomplète. Étape : $InstallStep. Destination : $INSTDIR. Les fichiers existants sont conservés."
LangString InstallFailed ${LANG_GERMAN} "Installation fehlgeschlagen. Schritt: $InstallStep. Ziel: $INSTDIR. Vorhandene Dateien bleiben erhalten."
LangString InstallFailed ${LANG_RUSSIAN} "Установка не завершена. Этап: $InstallStep. Путь: $INSTDIR. Существующие файлы сохранены."
LangString InstallFailed ${LANG_PORTUGUESE} "Instalação incompleta. Etapa: $InstallStep. Destino: $INSTDIR. Os arquivos existentes foram mantidos."

!include "installer-directory.nsh"

; Return 1 only after reading the actual .lnk target, never from its filename.
; Do not Resolve: shell link tracking must not retarget another installation.
; Input: expected installed exe on the stack. Output: ownership flag on stack.
!macro IsDesktopShortcutOwned Prefix
Function ${Prefix}IsDesktopShortcutOwned
 Exch $6
 Push $0
 Push $1
 Push $2
 Push $3
 Push $4
 Push $5
 StrCpy $5 0
 Push "$DESKTOP"
 Call ${Prefix}IsOwnedDirectorySafe
 Pop $0
 StrCmp $0 "1" 0 desktop_owned_done
 System::Call 'kernel32::GetFileAttributesW(w "$DESKTOP\DSH-MyGo.lnk") i.r0'
 IntCmp $0 -1 desktop_owned_done
 IntOp $0 $0 & 0x410 ; refuse directories and reparse points
 IntCmp $0 0 0 desktop_owned_done desktop_owned_done
 System::Call 'ole32::CoInitializeEx(p 0, i 2) i.r4'
 StrCpy $0 0
 StrCpy $1 0
 !insertmacro ComHlpr_CreateInProcInstance ${CLSID_ShellLink} ${IID_IShellLink} r0 ""
 StrCmp $0 0 desktop_owned_com_done
 ${IUnknown::QueryInterface} $0 '("${IID_IPersistFile}",.r1)'
 StrCmp $1 0 desktop_owned_release_link
 ${IPersistFile::Load} $1 '("$DESKTOP\DSH-MyGo.lnk",0).r3'
 StrCmp $3 0 0 desktop_owned_release_file
 StrCpy $2 ""
 ${IShellLink::GetPath} $0 '(.r2,${NSIS_MAX_STRLEN},0,4).r3'
 StrCmp $3 0 0 desktop_owned_release_file
 StrCmp $2 "" desktop_owned_release_file
 ClearErrors
 GetFullPathName $2 "$2"
 GetFullPathName $3 "$6"
 IfErrors desktop_owned_release_file
 StrCmp $2 $3 0 desktop_owned_release_file
 StrCpy $5 1
 desktop_owned_release_file:
 ${IUnknown::Release} $1 ""
 desktop_owned_release_link:
 ${IUnknown::Release} $0 ""
 desktop_owned_com_done:
 IntCmp $4 0 desktop_owned_uninitialize desktop_owned_done desktop_owned_uninitialize
 desktop_owned_uninitialize:
 System::Call 'ole32::CoUninitialize()'
 desktop_owned_done:
 StrCpy $6 $5
 Pop $5
 Pop $4
 Pop $3
 Pop $2
 Pop $1
 Pop $0
 Exch $6
FunctionEnd
!macroend
!insertmacro IsDesktopShortcutOwned ""
!insertmacro IsDesktopShortcutOwned "un."

!macro RemoveOwnedDesktopShortcut Prefix
Function ${Prefix}RemoveOwnedDesktopShortcut
 Push $0
 Push "$INSTDIR\DSH-MyGo.exe"
 Call ${Prefix}IsDesktopShortcutOwned
 Pop $0
 ClearErrors
 StrCmp $0 "1" 0 desktop_remove_done
 Delete "$DESKTOP\DSH-MyGo.lnk"
 desktop_remove_done:
 Pop $0
FunctionEnd
!macroend
!insertmacro RemoveOwnedDesktopShortcut ""
!insertmacro RemoveOwnedDesktopShortcut "un."

Function .onInit
 SetShellVarContext current
 ; A saved opt-out survives upgrades. For pre-option installs, preserve whether
 ; this user's desktop actually contains a link to the registered installation.
 ClearErrors
 ReadRegDWORD $CreateDesktopShortcut HKCU "Software\DSH-MyGo" "CreateDesktopShortcut"
 IfErrors desktop_choice_legacy
 StrCmp $CreateDesktopShortcut "0" desktop_choice_arguments
 StrCmp $CreateDesktopShortcut "1" desktop_choice_arguments
 desktop_choice_legacy:
 StrCpy $CreateDesktopShortcut 1
 ReadRegStr $0 HKCU "Software\DSH-MyGo" "InstallDir"
 StrCmp $0 "" desktop_choice_arguments
 IfFileExists "$0\DSH-MyGo.exe" 0 desktop_choice_arguments
 Push "$0\DSH-MyGo.exe"
 Call IsDesktopShortcutOwned
 Pop $CreateDesktopShortcut
 desktop_choice_arguments:
 ; Explicit command-line choice wins for silent installs and UI automation.
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/CREATE_DESKTOP_SHORTCUT=" $1
 IfErrors desktop_choice_done
 StrCmp $1 "0" desktop_choice_override
 StrCmp $1 "1" desktop_choice_override
 DetailPrint "CREATE_DESKTOP_SHORTCUT must be 0 or 1."
 IfSilent desktop_choice_invalid
 MessageBox MB_OK|MB_ICONSTOP "CREATE_DESKTOP_SHORTCUT must be 0 or 1."
 desktop_choice_invalid:
 SetErrorLevel 4
 Quit
 desktop_choice_override:
 StrCpy $CreateDesktopShortcut $1
 desktop_choice_done:
FunctionEnd

Function DesktopShortcutPageCreate
 !insertmacro MUI_HEADER_TEXT "$(DesktopShortcutTitle)" "$(DesktopShortcutDescription)"
 nsDialogs::Create 1018
 Pop $DesktopShortcutDialog
 StrCmp $DesktopShortcutDialog error 0 +2
 Abort
 ${NSD_CreateCheckBox} 0 10u 100% 32u "$(DesktopShortcutLabel)"
 Pop $DesktopShortcutCheckbox
 ${NSD_SetState} $DesktopShortcutCheckbox $CreateDesktopShortcut
 ${NSD_OnClick} $DesktopShortcutCheckbox DesktopShortcutChanged
 nsDialogs::Show
FunctionEnd

Function DesktopShortcutChanged
 Pop $0
 ${NSD_GetState} $DesktopShortcutCheckbox $CreateDesktopShortcut
FunctionEnd

Function DesktopShortcutPageLeave
 ${NSD_GetState} $DesktopShortcutCheckbox $CreateDesktopShortcut
FunctionEnd

Function ApplyDesktopShortcutChoice
 StrCmp $CreateDesktopShortcut "1" desktop_create
 Call RemoveOwnedDesktopShortcut
 Return
 desktop_create:
 ; Never overwrite a user's same-name link (or a directory/unreadable link).
 IfFileExists "$DESKTOP\DSH-MyGo.lnk" 0 desktop_create_new
 Push "$INSTDIR\DSH-MyGo.exe"
 Call IsDesktopShortcutOwned
 Pop $0
 StrCmp $0 "1" desktop_create_new
 DetailPrint "Desktop shortcut already exists and is not owned by this installation."
 SetErrors
 Return
 desktop_create_new:
 ClearErrors
 CreateShortcut "$DESKTOP\DSH-MyGo.lnk" "$INSTDIR\DSH-MyGo.exe"
FunctionEnd



!macro EnsureApplicationClosed Prefix
Function ${Prefix}EnsureApplicationClosed
 ${Prefix}retry:
 IfFileExists "$INSTDIR\DSH-MyGo.exe" 0 ${Prefix}done
 System::Call 'kernel32::CreateFileW(w "$INSTDIR\DSH-MyGo.exe", i 0x40000000, i 7, p 0, i 3, i 128, p 0) p.r0'
 IntCmp $0 -1 ${Prefix}busy
 System::Call 'kernel32::CloseHandle(p r0)'
 Goto ${Prefix}done
 ${Prefix}busy:
 DetailPrint "$(CloseRunningApp) Stage: $InstallStep. Target: $INSTDIR"
 IfSilent ${Prefix}abort
 MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(CloseRunningApp) Stage: $InstallStep. Target: $INSTDIR" IDRETRY ${Prefix}retry
 ${Prefix}abort:
 SetErrorLevel 2
 Abort
 ${Prefix}done:
FunctionEnd
!macroend
!insertmacro EnsureApplicationClosed ""
!insertmacro EnsureApplicationClosed "un."

; This product owns dsh-mygo:// and nothing else. Every build before the protocol
; fix also claimed dsh:// from the official DSH, which left that client without
; its deep links until DSH-MyGo was uninstalled. Repair runs on install and on
; uninstall and never touches a handler another product has registered: only a
; command that still ends in "\DSH-MyGo.exe" "%1" is this product's to give back.
!macro IsDshMyGoCommand Prefix
Function ${Prefix}IsDshMyGoCommand
 Exch $0
 Push $1
 Push $2
 StrCpy $2 0
 StrLen $1 $0
 IntCmp $1 19 dsh_command_result dsh_command_result
 StrCpy $1 $0 18 -18
 StrCmp $1 'DSH-MyGo.exe" "%1"' 0 dsh_command_result
 StrCpy $1 $0 1 -19
 StrCmp $1 "\" 0 dsh_command_result
 StrCpy $2 1
 dsh_command_result:
 StrCpy $0 $2
 Pop $2
 Pop $1
 Exch $0
FunctionEnd
!macroend
!insertmacro IsDshMyGoCommand ""
!insertmacro IsDshMyGoCommand "un."

; Without a recorded earlier command this user-level dsh key is this product's
; own creation, so deleting it restores whatever the machine-level registration
; was. A recorded command is written back verbatim; the friendly name this build
; used is removed rather than replaced with a guess.
!macro RepairLegacyDshScheme Prefix
Function ${Prefix}RepairLegacyDshScheme
 StrCpy $DshRepairFailed 0
 Push $0
 Push $1
 Push $2
 ReadRegStr $0 HKCU "Software\Classes\dsh\shell\open\command" ""
 StrCmp $0 "" legacy_dsh_forget
 Push $0
 Call ${Prefix}IsDshMyGoCommand
 Pop $1
 StrCmp $1 "1" 0 legacy_dsh_forget
 ReadRegStr $2 HKCU "Software\DSH-MyGo" "PreviousDSHCommand"
 StrCmp $2 "" legacy_dsh_delete
 Push $2
 Call ${Prefix}IsDshMyGoCommand
 Pop $1
 StrCmp $1 "1" legacy_dsh_delete
 ClearErrors
 WriteRegStr HKCU "Software\Classes\dsh\shell\open\command" "" "$2"
 IfErrors legacy_dsh_failed
 DeleteRegValue HKCU "Software\Classes\dsh" ""
 Goto legacy_dsh_forget
 legacy_dsh_delete:
 ClearErrors
 DeleteRegKey HKCU "Software\Classes\dsh"
 IfErrors legacy_dsh_failed
 legacy_dsh_forget:
 ClearErrors
 DeleteRegValue HKCU "Software\DSH-MyGo" "PreviousDSHCommand"
 DeleteRegValue HKCU "Software\DSH-MyGo" "ProtocolRegistered"
 Goto legacy_dsh_done
 legacy_dsh_failed:
 StrCpy $DshRepairFailed 1
 legacy_dsh_done:
 Pop $2
 Pop $1
 Pop $0
FunctionEnd
!macroend
!insertmacro RepairLegacyDshScheme ""
!insertmacro RepairLegacyDshScheme "un."

Section "DSH-MyGo" SEC_MAIN
 SetShellVarContext current
 StrCpy $InstallStep "validating installation directory"
 Call ValidateInstallDirectory
 StrCpy $InstallStep "checking running application before installation"
 Call EnsureApplicationClosed
 ; Extraction must fail without a retry dialog in silent mode.
 SetOverwrite try
 StrCpy $InstallStep "creating the installation directory"
 ClearErrors
 SetOutPath "$INSTDIR"
 IfErrors install_failed
 StrCpy $InstallStep "extracting the application payload"
 ClearErrors
 File /r /x "build-audit.json" "${PAYLOAD_DIR}\*"
 IfErrors install_failed
 StrCpy $InstallStep "writing HKCU registration"
 ClearErrors
 WriteRegStr HKCU "Software\DSH-MyGo" "InstallDir" "$INSTDIR"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "DisplayName" "DSH-MyGo"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "DisplayVersion" "${VERSION}"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "Publisher" "DSH-MyGo"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "DisplayIcon" "$INSTDIR\DSH-MyGo.exe"
 IfErrors install_failed
 ClearErrors
 WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "NoModify" 1
 IfErrors install_failed
 ClearErrors
 WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo" "NoRepair" 1
 IfErrors install_failed
 StrCpy $InstallStep "releasing a legacy dsh:// handler"
 Call RepairLegacyDshScheme
 StrCmp $DshRepairFailed "1" install_failed
 StrCpy $InstallStep "registering the dsh-mygo:// protocol"
 ClearErrors
 WriteRegStr HKCU "Software\Classes\dsh-mygo" "" "URL:DSH-MyGo Protocol"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Classes\dsh-mygo" "URL Protocol" ""
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Classes\dsh-mygo\DefaultIcon" "" "$INSTDIR\DSH-MyGo.exe,0"
 IfErrors install_failed
 ClearErrors
 WriteRegStr HKCU "Software\Classes\dsh-mygo\shell\open\command" "" '$\"$INSTDIR\DSH-MyGo.exe$\" $\"%1$\"'
 IfErrors install_failed
 StrCpy $InstallStep "creating the Start Menu directory"
 ClearErrors
 CreateDirectory "$SMPROGRAMS\DSH-MyGo"
 IfErrors install_failed
 StrCpy $InstallStep "creating Start Menu shortcuts"
 ClearErrors
 CreateShortcut "$SMPROGRAMS\DSH-MyGo\DSH-MyGo.lnk" "$INSTDIR\DSH-MyGo.exe"
 IfErrors install_failed
 ClearErrors
 CreateShortcut "$SMPROGRAMS\DSH-MyGo\Uninstall.lnk" "$INSTDIR\Uninstall.exe"
 IfErrors install_failed
 StrCpy $InstallStep "writing the uninstaller"
 ClearErrors
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 IfErrors install_failed
 StrCpy $InstallStep "applying the desktop shortcut choice (existing unrelated links are kept)"
 Call ApplyDesktopShortcutChoice
 IfErrors install_failed
 StrCpy $InstallStep "saving the desktop shortcut choice"
 ClearErrors
 WriteRegDWORD HKCU "Software\DSH-MyGo" "CreateDesktopShortcut" $CreateDesktopShortcut
 IfErrors install_failed

 Goto install_done
 install_failed:
 DetailPrint "$(InstallFailed)"
 IfSilent install_abort
 MessageBox MB_OK|MB_ICONSTOP "$(InstallFailed)"
 install_abort:
 SetErrorLevel 1
 Abort
 install_done:
SectionEnd
Section "Uninstall"
 SetShellVarContext current
 StrCpy $InstallStep "validating removal directory"
 Call un.ValidateInstallDirectory
 StrCpy $InstallStep "checking running application before removal"
 Call un.EnsureApplicationClosed
 Call un.RemoveOwnedDesktopShortcut
 Delete "$SMPROGRAMS\DSH-MyGo\DSH-MyGo.lnk"
 Delete "$SMPROGRAMS\DSH-MyGo\Uninstall.lnk"
 RMDir "$SMPROGRAMS\DSH-MyGo"
 ; An installation that predates the protocol fix still holds dsh://; give it
 ; back before the product registration is deleted.
 Call un.RepairLegacyDshScheme
 ReadRegStr $0 HKCU "Software\Classes\dsh-mygo\shell\open\command" ""
 StrCmp $0 '$\"$INSTDIR\DSH-MyGo.exe$\" $\"%1$\"' 0 mygo_protocol_kept
 DeleteRegKey HKCU "Software\Classes\dsh-mygo"
 mygo_protocol_kept:
 DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\DSH-MyGo"
 DeleteRegKey HKCU "Software\DSH-MyGo"
 ; Only paths compiled from this staged payload belong to this installer.
 ; Nonrecursive RMDir leaves every directory containing unknown files intact.
 StrCpy $InstallStep "removing owned application files"
 SetOutPath "$TEMP"
 !insertmacro UninstallOwnedFiles
SectionEnd
