; Installs Shotcaller for one person, so it needs no administrator.
; scripts/build-windows.sh gives VERSION, FILES, ICON and OUTPUT.
Unicode true
!include LogicLib.nsh
!include MUI2.nsh
!include WinVer.nsh
!include x64.nsh

!define UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\Shotcaller"
!define WEBVIEW2 "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "Shotcaller"
OutFile "${OUTPUT}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\Shotcaller"
SetCompressor /SOLID lzma

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\shotcaller.exe"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Shotcaller"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Shotcaller installer"

; Windows does not let a running program be replaced.
!macro StopIfRunning program
  ${If} ${FileExists} "$INSTDIR\${program}"
    ClearErrors
    FileOpen $0 "$INSTDIR\${program}" a
    ${If} ${Errors}
      MessageBox MB_OK|MB_ICONEXCLAMATION "Quit Shotcaller first, then try again." /SD IDOK
      SetErrorLevel 2
      Abort
    ${EndIf}
    FileClose $0
  ${EndIf}
!macroend

; Puts the version of the WebView2 runtime in $0, or nothing. The installer is a
; 32-bit program, so Windows shows it the 32-bit registry, where Edge writes.
!macro FindWebView2
  ReadRegStr $0 HKLM "Software\${WEBVIEW2}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\${WEBVIEW2}" "pv"
    ${If} $0 == "0.0.0.0"
      StrCpy $0 ""
    ${EndIf}
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${AtLeastWin10}
  ${OrIfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "Shotcaller needs 64-bit Windows 10 or later." /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}
FunctionEnd

Section
  !insertmacro StopIfRunning "shotcaller.exe"
  !insertmacro StopIfRunning "shotcaller-runner.exe"

  !insertmacro FindWebView2
  ${If} $0 == ""
    DetailPrint "Installing the Microsoft Edge WebView2 runtime"
    InitPluginsDir
    File "/oname=$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" "${FILES}/MicrosoftEdgeWebview2Setup.exe"
    ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $1
    !insertmacro FindWebView2
    ${If} $0 == ""
      MessageBox MB_OK|MB_ICONSTOP "The WebView2 runtime could not be installed (error $1). Check the internet connection, then try again." /SD IDOK
      SetErrorLevel 3
      Abort
    ${EndIf}
  ${EndIf}

  SetOutPath "$INSTDIR"
  File "/oname=shotcaller.exe" "${FILES}/shotcaller.exe"
  File "/oname=shotcaller-runner.exe" "${FILES}/shotcaller-runner.exe"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Shotcaller.lnk" "$INSTDIR\shotcaller.exe"

  WriteRegStr HKCU "${UNINSTALL}" "DisplayName" "Shotcaller"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL}" "DisplayIcon" "$INSTDIR\shotcaller.exe"
  WriteRegStr HKCU "${UNINSTALL}" "Publisher" "Brennan Stehling"
  WriteRegStr HKCU "${UNINSTALL}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL}" "NoRepair" 1
SectionEnd

; Settings stay, and so does the WebView2 runtime, which other apps use.
Section "Uninstall"
  !insertmacro StopIfRunning "shotcaller.exe"
  !insertmacro StopIfRunning "shotcaller-runner.exe"
  Delete "$INSTDIR\shotcaller.exe"
  Delete "$INSTDIR\shotcaller-runner.exe"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Shotcaller.lnk"
  DeleteRegKey HKCU "${UNINSTALL}"
SectionEnd
