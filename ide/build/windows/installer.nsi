; Per-user installer for both Windows architectures, with no administrator
; prompt. Build from the repository root after pack has run for amd64 and arm64:
;   makensis -DVERSION=0.1.0 -DDIST=C:\...\dist -DOUT=C:\...\setup.exe ide\build\windows\installer.nsi
; The programs are not code signed.
Unicode true
!include "MUI2.nsh"
!include "x64.nsh"

!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\FlockdeckIDE"

Name "Flockdeck"
OutFile "${OUT}"
; Not the old app's folder: both programs are called flockdeck.exe.
InstallDir "$LOCALAPPDATA\Programs\Flockdeck IDE"
RequestExecutionLevel user
ManifestDPIAware true
!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  SetOutPath $INSTDIR
  ${If} ${IsNativeARM64}
    File "${DIST}\bin\windows_arm64\flockdeck.exe"
    File "${DIST}\bin\windows_arm64\flockdeck-app.exe"
  ${Else}
    File "${DIST}\bin\windows_amd64\flockdeck.exe"
    File "${DIST}\bin\windows_amd64\flockdeck-app.exe"
  ${EndIf}
  IfErrors 0 +2
    Abort "Could not write the programs. Quit Flockdeck (Settings, Updates, Quit Flockdeck) and run this again."
  File "..\..\..\LICENSE"
  File "..\..\..\THIRD-PARTY-NOTICES.md"
  File "icon.ico"
  CreateShortcut "$SMPROGRAMS\Flockdeck.lnk" "$INSTDIR\flockdeck-app.exe" "" "$INSTDIR\icon.ico"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "Flockdeck"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "Publisher" "Flockdeck"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\icon.ico"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  ; Only what was put here, with what an update leaves beside it. The state
  ; directory, with the paired devices and settings, stays.
  Delete "$INSTDIR\flockdeck.exe"
  Delete "$INSTDIR\flockdeck.exe.old"
  Delete "$INSTDIR\flockdeck.exe.old-*"
  Delete "$INSTDIR\flockdeck.exe.new"
  Delete "$INSTDIR\flockdeck-app.exe"
  Delete "$INSTDIR\flockdeck-app.exe.old"
  Delete "$INSTDIR\flockdeck-app.exe.old-*"
  Delete "$INSTDIR\flockdeck-app.exe.new"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.md"
  Delete "$INSTDIR\icon.ico"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Flockdeck.lnk"
  DeleteRegKey HKCU "${KEY}"
  ; Starting at sign-in, which the host added for this user, and Task
  ; Manager's state for it. Where it was on, the choice in the state directory
  ; goes too, so that a reinstall turns it on again; one turned off stays off.
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Flockdeck"
  StrCmp $0 "" +2
    Delete "$APPDATA\flockdeck-ide\autostart.json"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Flockdeck"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run" "Flockdeck"
SectionEnd
