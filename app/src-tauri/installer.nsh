; The template installs in %LOCALAPPDATA%\Tofu, which on Windows is also
; %LOCALAPPDATA%\tofu: the daemon's data folder (DESIGN §21).
!macro TOFU_FOLDER
  ${If} $INSTDIR == "$LOCALAPPDATA\Tofu"
    StrCpy $INSTDIR "$LOCALAPPDATA\Programs\Tofu"
  ${EndIf}
!macroend

; Before the pages are shown…
!define MUI_CUSTOMFUNCTION_GUIINIT TofuFolder
Function TofuFolder
  !insertmacro TOFU_FOLDER
FunctionEnd

; The daemon's program can't be replaced while it runs. Agents keep running in
; the multiplexer, and the app starts the daemon again.
!macro TOFU_STOP
  ${If} ${FileExists} "$INSTDIR\tofu.exe"
    nsExec::Exec '"$INSTDIR\tofu.exe" stop'
    Pop $0
    Sleep 500
  ${EndIf}
!macroend

; …and in a silent install, which has none.
!macro NSIS_HOOK_PREINSTALL
  !insertmacro TOFU_FOLDER
  SetOutPath $INSTDIR
  !insertmacro TOFU_STOP
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  !insertmacro TOFU_STOP
  ${If} $UpdateMode <> 1
    ; "Open when you sign in"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Tofu"
  ${EndIf}
!macroend
