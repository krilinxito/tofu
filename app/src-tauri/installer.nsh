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

; Coding agents keep `tofu mcp` running from the same file (ADR 0036), and
; stopping it would take their tools away. Windows can't overwrite a program in
; use but can rename it: they go on with the old one until they close, and the
; next update deletes it.
!macro TOFU_ASIDE
  Delete "$INSTDIR\tofu.exe.old*"
  ${If} ${FileExists} "$INSTDIR\tofu.exe"
    ClearErrors
    Delete "$INSTDIR\tofu.exe"
    ${If} ${Errors}
      StrCpy $0 0
      ${Do}
        IntOp $0 $0 + 1
      ${LoopWhile} ${FileExists} "$INSTDIR\tofu.exe.old$0"
      ClearErrors
      Rename "$INSTDIR\tofu.exe" "$INSTDIR\tofu.exe.old$0"
    ${EndIf}
  ${EndIf}
  ClearErrors
!macroend

; …and in a silent install, which has none.
!macro NSIS_HOOK_PREINSTALL
  !insertmacro TOFU_FOLDER
  SetOutPath $INSTDIR
  !insertmacro TOFU_STOP
  !insertmacro TOFU_ASIDE
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  !insertmacro TOFU_STOP
  Delete "$INSTDIR\tofu.exe.old*"
  ${If} $UpdateMode <> 1
    ; "Open when you sign in"
    DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "Tofu"
  ${EndIf}
!macroend
