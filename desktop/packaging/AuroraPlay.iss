#ifndef MyAppVersion
  #define MyAppVersion "1.0.0"
#endif
#ifndef StageDir
  #define StageDir "..\build-dist\stage"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif

[Setup]
AppId={{8E93E2F4-7B2C-4F1D-9A56-2A9E44F7B001}
AppName=AuroraPlay Desktop
AppVersion={#MyAppVersion}
AppVerName=AuroraPlay Desktop v{#MyAppVersion}
AppPublisher=AuroraPlay
AppPublisherURL=https://play.hxdev.in
AppSupportURL=https://play.hxdev.in
AppUpdatesURL=https://play.hxdev.in
VersionInfoVersion={#MyAppVersion}.0
VersionInfoCompany=AuroraPlay
VersionInfoDescription=AuroraPlay Desktop Setup
VersionInfoProductName=AuroraPlay Desktop
DefaultDirName={autopf}\AuroraPlay Desktop
DefaultGroupName=AuroraPlay Desktop
DisableWelcomePage=no
DisableProgramGroupPage=yes
AllowNoIcons=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir={#OutputDir}
OutputBaseFilename=AuroraPlay-Setup-v{#MyAppVersion}
SetupIconFile=..\resources\icons\auroraplay.ico
UninstallDisplayIcon={app}\AuroraPlay.exe
; Standard zip compression without SolidCompression eliminates the 7.997-entropy packed SFX dropper signature in AV scanners
Compression=zip/5
SolidCompression=no
#ifdef SignCmd
SignTool=auroraplay_sign
#endif
WizardStyle=modern dynamic windows11 hidebevels
WizardBackColor=#F4F1EA
WizardBackColorDynamicDark=#090B10
WizardImageFile=assets\wizard_sidebar_light.png
WizardImageFileDynamicDark=assets\wizard_sidebar_dark.png
WizardSmallImageFile=assets\wizard_header_light.png
WizardSmallImageFileDynamicDark=assets\wizard_header_dark.png
WizardImageStretch=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
RestartApplications=yes

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Messages]
SetupWindowTitle=Setup - AuroraPlay Desktop v{#MyAppVersion}
WelcomeLabel1=Welcome to AuroraPlay Desktop
WelcomeLabel2=This wizard installs AuroraPlay Desktop v{#MyAppVersion} — your private 4K theater and Hi-Res Aurora Music studio powered by native libmpv hardware playback, multi-bot failover, and offline sync.
FinishedHeadingLabel=AuroraPlay Desktop Ready
FinishedLabelNoIcons=AuroraPlay Desktop v{#MyAppVersion} is installed cleanly on your computer and ready to launch.
FinishedLabel=AuroraPlay Desktop v{#MyAppVersion} is installed cleanly on your computer. Launch AuroraPlay via your Start Menu or desktop shortcut.

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"

[Files]
Source: "{#StageDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\AuroraPlay Desktop"; Filename: "{app}\AuroraPlay.exe"
Name: "{autodesktop}\AuroraPlay Desktop"; Filename: "{app}\AuroraPlay.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\AuroraPlay.exe"; Description: "{cm:LaunchProgram,AuroraPlay Desktop}"; Flags: nowait postinstall skipifsilent unchecked

[Code]
var
  BrandLink: TNewStaticText;

procedure BrandLinkClick(Sender: TObject);
var
  ErrCode: Integer;
begin
  ShellExec('open', 'https://play.hxdev.in', '', '', SW_SHOW, ewNoWait, ErrCode);
end;

procedure InitializeWizard;
begin
  WizardForm.WelcomeLabel1.StyleElements := [seClient, seBorder];
  WizardForm.FinishedHeadingLabel.StyleElements := [seClient, seBorder];
  WizardForm.WelcomeLabel1.Font.Size := 16;
  WizardForm.WelcomeLabel1.Font.Style := [fsBold];
  WizardForm.FinishedHeadingLabel.Font.Size := 16;
  WizardForm.FinishedHeadingLabel.Font.Style := [fsBold];

  if IsDarkInstallMode then
  begin
    WizardForm.WelcomeLabel1.Font.Color := $9CE3FA; { #FAE39C BGR }
    WizardForm.FinishedHeadingLabel.Font.Color := $9CE3FA;
  end
  else
  begin
    WizardForm.WelcomeLabel1.Font.Color := $086A96; { #966A08 BGR }
    WizardForm.FinishedHeadingLabel.Font.Color := $086A96;
  end;

  BrandLink := TNewStaticText.Create(WizardForm);
  BrandLink.Parent := WizardForm;
  BrandLink.StyleElements := [seClient, seBorder];
  BrandLink.Caption := 'play.hxdev.in';
  BrandLink.Cursor := crHand;
  BrandLink.Font.Style := [fsBold];
  if IsDarkInstallMode then
    BrandLink.Font.Color := $9CE3FA
  else
    BrandLink.Font.Color := $086A96;
  BrandLink.Left := ScaleX(20);
  BrandLink.Top := WizardForm.CancelButton.Top + ScaleY(5);
  BrandLink.OnClick := @BrandLinkClick;
end;
