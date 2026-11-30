# FAI DeskLink in the Microsoft Store (MSIX)

The Store build is the same app built with `-tags store` and wrapped in an MSIX package.
The Microsoft Store signs it for free, so no code-signing certificate is needed for it.
The website EXE installer (`build.sh`, `cmd/setup`) is unchanged.

## What is different in the Store build

| Thing | Website EXE | Store MSIX |
|---|---|---|
| Updates | App checks `dist/latest.json` and installs | Off. The Store updates the app. Settings shows "Open Microsoft Store updates" |
| Start with Windows | Registry Run key, toggle in the app | Startup task in the manifest (`DeskLinkStart.exe` starts `KMShare.exe --background`). Users toggle it in Settings → Apps → Startup |
| Firewall | Admin prompt (netsh) | Rule in the manifest, added at install, private and domain networks, no prompt |
| VB-CABLE | App downloads and installs it | App only opens vb-audio.com. The Store copy does not install other software |
| FAI DeskLink Camera | Setup step or app button (admin prompt) | App button only (admin prompt), never at install |

The app's settings live inside the package (`%LOCALAPPDATA%\Packages\<name>\LocalCache`), so the
Store copy and an EXE copy do not share settings. Uninstall the EXE copy first: both use the same ports.

## Build

1. Fill `identity.json` from Partner Center → your app → Product management → **Product identity**:
   - `name` = Package/Identity/Name
   - `publisher` = Package/Identity/Publisher (starts with `CN=`)
   - `publisherDisplayName` = Package/Properties/PublisherDisplayName
   - `displayName` = the app name you reserved
2. GitHub → Actions → **Build Microsoft Store package** → Run workflow.
   Or on Windows: `pwsh packaging/msix/build-msix.ps1` (needs Go and the Windows SDK).
3. Download the `store-package` artifact. Upload `FAI-DeskLink-<version>.msixbundle` to Partner Center.

With an empty `identity.json` the build still works but makes a `-TEST` package the Store rejects.

## Test on your own PC before uploading

The package is unsigned, so install the unpacked folder instead:

1. Settings → System → For developers → turn on **Developer Mode**.
2. Uninstall the website version of FAI DeskLink.
3. Unzip the artifact, then in PowerShell: `Add-AppxPackage -Register .\layout-x64\AppxManifest.xml`
4. Open FAI DeskLink from Start. Remove it later with `Get-AppxPackage *DeskLink* | Remove-AppxPackage`.

## Partner Center answers

**Restricted capability `runFullTrust` (asked at submission):**
> FAI DeskLink is a Win32 desktop app (packaged with MSIX). It needs full trust to share the keyboard and mouse between computers (low-level input hooks and SendInput), to run in the notification area, and to share audio and the camera. It does not ask for administrator rights to run.

**Notes for certification:**
> DeskLink shares keyboard, mouse, clipboard, audio and camera between computers on the same local network. No account is needed. To test, install it on two PCs on the same LAN, set the same group key on both (Settings), then press Add computer. Optional extras, only when the user presses their button in the app: the virtual microphone needs the free third-party VB-CABLE driver, which the app links to on vb-audio.com (it does not download or install it); the FAI DeskLink Camera uses the built-in Windows 11 virtual camera API (MFCreateVirtualCamera) and asks for administrator approval once to register its media source. Updates come only from the Store.
