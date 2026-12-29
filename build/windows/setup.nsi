# The installer. It installs for the current user only, so Windows does not ask
# for an administrator, and it leaves the library and other apps alone.
Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!define NAME "Tez Reader - Native"
!define EXE "TezReader-Native.exe"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\TezReaderNative"
!define ID "TezReaderNative.book"

Name "${NAME}"
OutFile "..\bin\TezReader-Native-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\TezReaderNative"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"

VIProductVersion "1.0.0.0"
VIAddVersionKey "ProductName" "${NAME}"
VIAddVersionKey "FileDescription" "${NAME} Installer"
VIAddVersionKey "FileVersion" "1.0.0"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 LuciferG444"

!include "MUI2.nsh"
!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE}"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

# An app that is open cannot be replaced.
!macro closed
	again:
	FindWindow $0 "tez-reader-native"
	StrCmp $0 0 done
	IfSilent 0 +2
	Abort
	MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "${NAME} is open. Close it, then click Retry." IDRETRY again
	Abort
	done:
!macroend
Function .onInit
	!insertmacro closed
FunctionEnd
Function un.onInit
	!insertmacro closed
FunctionEnd

Section
	SetOutPath $INSTDIR
	File "..\bin\${EXE}"
	File "..\..\LICENSE"
	File "..\..\THIRD_PARTY_LICENSES.txt"
	CreateShortcut "$SMPROGRAMS\${NAME}.lnk" "$INSTDIR\${EXE}"
	CreateShortcut "$DESKTOP\${NAME}.lnk" "$INSTDIR\${EXE}"
	# Adds the app to "Open with". What opens books now stays as it is.
	WriteRegStr HKCU "Software\Classes\${ID}" "" "Book"
	WriteRegStr HKCU "Software\Classes\${ID}\DefaultIcon" "" "$INSTDIR\${EXE},0"
	WriteRegStr HKCU "Software\Classes\${ID}\shell\open\command" "" '"$INSTDIR\${EXE}" "%1"'
	WriteRegNone HKCU "Software\Classes\.epub\OpenWithProgids" "${ID}"
	WriteRegNone HKCU "Software\Classes\.pdf\OpenWithProgids" "${ID}"
	System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
	WriteUninstaller "$INSTDIR\uninstall.exe"
	WriteRegStr HKCU "${KEY}" "DisplayName" "${NAME}"
	WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\${EXE}"
	WriteRegStr HKCU "${KEY}" "Publisher" "LuciferG444"
	WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
	WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
	WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
	WriteRegDWORD HKCU "${KEY}" "NoModify" 1
	WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
SectionEnd

Section "uninstall"
	# Only what was installed. The library and the settings stay.
	Delete "$INSTDIR\${EXE}"
	Delete "$INSTDIR\LICENSE"
	Delete "$INSTDIR\THIRD_PARTY_LICENSES.txt"
	Delete "$INSTDIR\uninstall.exe"
	RMDir "$INSTDIR"
	Delete "$SMPROGRAMS\${NAME}.lnk"
	Delete "$DESKTOP\${NAME}.lnk"
	DeleteRegKey HKCU "Software\Classes\${ID}"
	DeleteRegValue HKCU "Software\Classes\.epub\OpenWithProgids" "${ID}"
	DeleteRegValue HKCU "Software\Classes\.pdf\OpenWithProgids" "${ID}"
	DeleteRegKey HKCU "${KEY}"
	System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd
