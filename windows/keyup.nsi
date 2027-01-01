; windows/keyup.nsi
; Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
; SPDX: GPL-3.0-only
;
; The Windows installer of KeyUp, made by .github/workflows/trainer.yml with
; NSIS. There are two: KeyUp-Setup.exe has everything, and KeyUp-Update.exe
; only what changes from one build to the next (the program and the small
; resource files), for who has KeyUp already.
;
;   makensis /DSRC=package /DOUT=KeyUp-Setup.exe /DVERSION=1.0.0.1 [/DUPDATE] keyup.nsi
;
; KeyUp's own updater (cmd/vice/keyup_update.go) starts KeyUp-Update.exe with
; /AUTO /D=<its folder>: that asks nothing, waits for KeyUp to close, and
; starts it again when it is done.
;
; It installs for the current user, so that it needs no administrator, and
; an update goes over the old version in the same folder. Settings are kept:
; they are not in this folder.

Unicode true
SetCompressor zlib ; the speech models hardly get smaller, whatever it is
ManifestDPIAware true

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

; The version is this one; of what the workflow gives only the last number is
; used, that of the build.
!define KEYUP_VERSION "0.1.0"
!searchparse "${VERSION}" "." _A "." _B "." BUILD
!undef VERSION
!define VERSION "${KEYUP_VERSION}.${BUILD}"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\KeyUp"

!ifdef UPDATE
  Name "KeyUp update"
!else
  Name "KeyUp"
!endif
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\KeyUp"
InstallDirRegKey HKCU "Software\KeyUp" "InstallDir"
RequestExecutionLevel user
BrandingText "KeyUp"

VIProductVersion "${VERSION}"
VIAddVersionKey "ProductName" "KeyUp"
VIAddVersionKey "FileDescription" "KeyUp installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "GPL-3.0"

!define MUI_ICON "keyup.ico"
!define MUI_UNICON "keyup.ico"
!define MUI_ABORTWARNING

!ifdef UPDATE
  !define MUI_DIRECTORYPAGE_TEXT_TOP "This updates KeyUp. Choose the folder that KeyUp is in now."
!else
  !define MUI_DIRECTORYPAGE_TEXT_TOP "KeyUp goes in this folder. To update a KeyUp you already have, choose its folder."
!endif
Var Auto
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipIfAuto
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE CheckFolder
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipIfAuto
!define MUI_FINISHPAGE_RUN "$INSTDIR\KeyUp.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Start KeyUp"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  StrCpy $Auto 0
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/AUTO" $1
  ${If} ${Errors}
    Return
  ${EndIf}
  StrCpy $Auto 1
  ${IfNot} ${FileExists} "$INSTDIR\resources\models\*.*"
    MessageBox MB_OK|MB_ICONEXCLAMATION "There is no KeyUp in $INSTDIR."
    Abort
  ${EndIf}
  ; KeyUp is closing: up to half a minute.
  StrCpy $2 0
  ${Do}
    ClearErrors
    FileOpen $0 "$INSTDIR\KeyUp.exe" a
    ${IfNot} ${Errors}
      FileClose $0
      Return
    ${EndIf}
    Sleep 250
    IntOp $2 $2 + 1
  ${LoopUntil} $2 > 120
  MessageBox MB_OK|MB_ICONEXCLAMATION "KeyUp is still running, or its folder can't be written to. Close KeyUp, and then start it and update again."
  Abort
FunctionEnd

Function SkipIfAuto
  ${If} $Auto == 1
    Abort
  ${EndIf}
FunctionEnd

; An update needs the rest of KeyUp to be there, and KeyUp must not run.
Function CheckFolder
!ifdef UPDATE
  ${IfNot} ${FileExists} "$INSTDIR\resources\models\*.*"
    MessageBox MB_OK|MB_ICONEXCLAMATION "There is no KeyUp in this folder.$\n$\nChoose the folder KeyUp is in, or install all of it with KeyUp-Setup.exe."
    Abort
  ${EndIf}
!endif
  ${If} ${FileExists} "$INSTDIR\KeyUp.exe"
    ClearErrors
    FileOpen $0 "$INSTDIR\KeyUp.exe" a
    ${If} ${Errors}
      MessageBox MB_OK|MB_ICONEXCLAMATION "KeyUp is running. Close it first, and then click again."
      Abort
    ${EndIf}
    FileClose $0
  ${EndIf}
FunctionEnd

Section "KeyUp"
  ${If} $Auto == 1
    SetAutoClose true
  ${EndIf}
  ; What is no longer in KeyUp must not stay behind: an old scenario that does
  ; not fit the new version keeps KeyUp from starting.
  RMDir /r "$INSTDIR\resources\scenarios"
  RMDir /r "$INSTDIR\resources\configurations"
  SetOutPath "$INSTDIR"
  File /r "${SRC}\*.*"

  WriteRegStr HKCU "Software\KeyUp" "InstallDir" "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall KeyUp.exe"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "KeyUp"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\KeyUp.exe"
  WriteRegStr HKCU "${UNINST}" "Publisher" "KeyUp"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\Uninstall KeyUp.exe"'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINST}" "EstimatedSize" "$0"

  ; KeyUp looks for its resources in the folder it starts in, which for a
  ; shortcut is the one of SetOutPath.
  SetOutPath "$INSTDIR"
  CreateShortcut "$SMPROGRAMS\KeyUp.lnk" "$INSTDIR\KeyUp.exe"
  CreateShortcut "$DESKTOP\KeyUp.lnk" "$INSTDIR\KeyUp.exe"
  ${If} $Auto == 1
    Exec '"$INSTDIR\KeyUp.exe"'
  ${EndIf}
SectionEnd

Section "Uninstall"
  ; Only what KeyUp put there, whatever else is in the folder.
  Delete "$INSTDIR\KeyUp.exe"
  Delete "$INSTDIR\SDL2.dll"
  Delete "$INSTDIR\lib*.dll"
  Delete "$INSTDIR\sherpa-onnx-c-api.dll"
  Delete "$INSTDIR\onnxruntime*.dll"
  Delete "$INSTDIR\vulkan-1.dll"
  RMDir /r "$INSTDIR\fonts"
  RMDir /r "$INSTDIR\resources"
  Delete "$INSTDIR\Uninstall KeyUp.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\KeyUp.lnk"
  Delete "$DESKTOP\KeyUp.lnk"
  DeleteRegKey HKCU "${UNINST}"
  DeleteRegKey HKCU "Software\KeyUp"
SectionEnd
