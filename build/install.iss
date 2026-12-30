; AniLoom Windows Installer Script
; This script is designed to be run from CI with files staged in the build directory

#define MyAppName "AniLoom"
#define MyAppVersion "0.1.0"
#define MyAppPublisher "AniLoom Team"
#define MyAppExeName "aniloom.exe"
#define MyAppId "10AECEDA-D723-47B3-8C3F-75BD40138B62"

[Setup]
AppId={{{#MyAppId}}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
; Install for the current user without requiring elevation.
DefaultDirName={localappdata}\Programs\{#MyAppName}
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
; Output directory is relative to the script location
OutputDir=..\dist
OutputBaseFilename=AniLoom-Installer-{#MyAppVersion}
UninstallDisplayIcon={app}\{#MyAppExeName}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
PrivilegesRequired=lowest
; Notify Explorer after changing HKCU\Environment so a new terminal sees PATH.
ChangesEnvironment=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "addtopath"; Description: "Add AniLoom to PATH"; GroupDescription: "User Integration:"; Flags: checkedonce

[Files]
; Main application binary (staged in build/staging directory)
Source: "staging\aniloom.exe"; DestDir: "{app}"; Flags: ignoreversion

Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion


[Icons]
; Start Menu shortcuts
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"

; Desktop shortcut (optional)
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Run]
; Option to run AniLoom after installation. The installer is already running
; without elevation, so this simply starts the app as the same user.
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent

[Code]
// Check if a path is already in the current user's PATH. Windows treats PATH
// entries case-insensitively, so this comparison does too.
function NeedsAddUserPath(Param: string): boolean;
var
  OrigPath: string;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OrigPath) then
  begin
    Result := True;
    exit;
  end;
  Result := Pos(Lowercase(';' + Param + ';'), Lowercase(';' + OrigPath + ';')) = 0;
end;

// Add one path to the current user's PATH, preserving every existing entry.
// This is done in [Code] instead of [Registry] so an empty PATH does not gain
// a leading semicolon and two entries cannot overwrite each other.
procedure AddUserPath(PathToAdd: string);
var
  OrigPath: string;
  NewPath: string;
begin
  if not NeedsAddUserPath(PathToAdd) then
    exit;

  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OrigPath) then
    OrigPath := '';

  if OrigPath = '' then
    NewPath := PathToAdd
  else if OrigPath[Length(OrigPath)] = ';' then
    NewPath := OrigPath + PathToAdd
  else
    NewPath := OrigPath + ';' + PathToAdd;

  RegWriteExpandStringValue(HKCU, 'Environment', 'Path', NewPath);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
  begin
    AddUserPath(ExpandConstant('{app}'));
  end;
end;

// Remove one path from the current user's PATH without touching any other
// entry. Called only from the uninstaller. Splitting and rejoining avoids the
// off-by-one of a Pos/Delete loop: the leading ';' added for the first entry
// shifts the index, which used to leave a stray ';' behind. Empty entries in
// the middle are preserved; a trailing separator is normalized away.
procedure RemoveUserPath(PathToRemove: string);
var
  OrigPath: string;
  Parts: TArrayOfString;
  Kept: TArrayOfString;
  I, Count: Integer;
  NewPath: string;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', OrigPath) then
    exit;

  Parts := StringSplit(OrigPath, [';'], stAll);
  SetArrayLength(Kept, GetArrayLength(Parts));
  Count := 0;
  for I := 0 to GetArrayLength(Parts) - 1 do
  begin
    if not SameText(Parts[I], PathToRemove) then
    begin
      Kept[Count] := Parts[I];
      Count := Count + 1;
    end;
  end;
  SetArrayLength(Kept, Count);
  NewPath := StringJoin(';', Kept);

  if NewPath <> OrigPath then
    RegWriteExpandStringValue(HKCU, 'Environment', 'Path', NewPath);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    RemoveUserPath(ExpandConstant('{app}'));
  end;
end;
