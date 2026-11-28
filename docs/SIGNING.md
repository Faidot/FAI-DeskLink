# Code signing: removing the "unsafe app" warnings

Windows SmartScreen ("Windows protected your PC", *Unknown publisher*) and macOS Gatekeeper
("Apple could not verify FAI DeskLink…") warn about every app that is not signed with a
certificate they trust. No code change can remove that. Only a signature from a trusted
certificate can. FAI DeskLink's build is ready for one: add the certificate and the warnings go away.

Never paste certificates, passwords or keys into a chat, an issue or a commit. Store them only
as GitHub repository secrets or in your own keychain.

## macOS: Apple Developer ID + notarization

| What | Cost | Where |
|---|---|---|
| Apple Developer Program (organisation or individual) | 99 USD / year | developer.apple.com/programs |

1. Enrol in the Apple Developer Program. An organisation needs a D-U-N-S number.
2. In Xcode → Settings → Accounts → Manage Certificates, create a **Developer ID Application** certificate.
   You can also create it at developer.apple.com → Certificates.
3. Export it from Keychain Access as a `.p12` file with a password.
4. At appleid.apple.com, create an **app-specific password** for notarization.
5. GitHub → the repository → Settings → Secrets and variables → Actions. Add these secrets:
   - `MAC_CERT_P12` = the output of `base64 -i DeveloperID.p12`
   - `MAC_CERT_PASS` = the .p12 password
   - `MAC_SIGN_ID` = `Developer ID Application: <Name> (<TEAMID>)`
   - `APPLE_ID`, `APPLE_TEAM_ID`, `APPLE_APP_PASSWORD`
6. Run the **Build Mac DMG** action. It imports the certificate into a temporary keychain and
   signs with the hardened runtime (`assets/entitlements.plist`: microphone and camera). It then
   notarizes the DMG with Apple and staples the ticket.

To sign on your own Mac instead:

```bash
xcrun notarytool store-credentials fdl --apple-id you@example.com --team-id TEAMID   # asks for the app password
MAC_SIGN_ID="Developer ID Application: <Name> (TEAMID)" NOTARY_PROFILE=fdl ./build.sh
spctl -a -vv -t install dist/FAI-DeskLink-macOS.dmg    # should say: accepted, source=Notarized Developer ID
```

Note: the first Developer ID build changes the app's signature. macOS then asks once more for
Accessibility, Input Monitoring, Microphone and Camera.

## Windows: Authenticode

| Option | Cost (approx.) | Notes |
|---|---|---|
| **Azure Trusted Signing** | about 10 USD / month | Cheapest. Microsoft-backed, so SmartScreen trust builds quickly. Needs an Azure subscription and identity validation of the organisation (3+ years in business). Signs on a Windows runner (`azure/trusted-signing-action`). |
| OV code-signing certificate (Sectigo, DigiCert, SSL.com…) | 200–400 USD / year | Since 2023 the key must live on a hardware token or a cloud HSM. SmartScreen warnings fade as downloads build reputation. |
| EV code-signing certificate | 300–600 USD / year | Same hardware or HSM rules. Since 2024 it no longer gets instant SmartScreen trust, so OV or Trusted Signing is usually enough. |

`build.sh` signs `KMShare.exe` (before it is packed into the installer) and the setup exe when one of these is set:

```bash
# a .pfx file (needs osslsigncode: brew install osslsigncode / apt install osslsigncode)
WIN_PFX=cert.pfx WIN_PFX_PASS='…' ./build.sh

# any other signer (cloud HSM / Trusted Signing CLI): a command that signs the file given as $1
WIN_SIGN_CMD="./sign-with-my-hsm.sh" ./build.sh
```

Check the result on Windows: right-click the exe → Properties → **Digital Signatures**, or run
`Get-AuthenticodeSignature .\FAI-DeskLink-Setup-x64.exe`.

## Until then

- **Windows:** More info → **Run anyway**.
- **Mac:** right-click the app → **Open** → **Open**. On macOS 15 and later, use System Settings →
  Privacy & Security → **Open Anyway**.
