# CoAI desktop app (Windows)

The app is a Tauri 1.5 window that opens https://chat.zmindai.com, so the
website, login and points are shared and site updates need no new release.
`offline/index.html` is only shown if the site cannot be reached.

## Build the Windows installer on Linux (cross-compile)

    apt-get install -y nsis lld llvm clang
    rustup target add x86_64-pc-windows-msvc
    cargo install --locked cargo-xwin
    cd app && XWIN_ACCEPT_LICENSE=1 npx tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc --bundles nsis

Notes from the first build (tauri-cli 1.5.6):

- The bundler downloads two NSIS plugins with its own certificate store; behind
  a TLS-inspecting proxy, download them with curl into
  `~/.cache/tauri/NSIS/Plugins/x86-unicode/` (`ApplicationID.dll` from
  NSIS-ApplicationID.zip `ReleaseUnicode/`, and `nsis_tauri_utils.dll` v0.2.1).
- Cross-builds name the program `CoAI.exe` while the NSIS script expects
  `co-ai.exe`: copy it and run `makensis` on
  `src-tauri/target/x86_64-pc-windows-msvc/release/nsis/x64/installer.nsi`;
  the installer is written next to it as `nsis-output.exe`.
- Before `makensis`, always run
  `python3 src-tauri/installer/patch_nsis.py src-tauri/target/x86_64-pc-windows-msvc/release/nsis/x64`.
  Tauri's script asks about shortcuts twice (Start menu page, then a desktop
  box on the last page that is ticked no matter what); the patch names the
  Start menu box for what it does and leaves the desktop box unticked when
  the user said no on the Start menu page (since 1.0.1).
- Rename the result `CoAI_<version>_x64-setup.exe`, put it in
  `app/public/download/` and update the link and version in
  `app/public/download.html`.

The installer is unsigned (Windows SmartScreen asks once), installs for the
current user without admin rights, and downloads the WebView2 runtime if the
PC does not have it.

## Offline installer (WebView2 included, ~210 MB)

For PCs that lack WebView2 and cannot download it, build a second installer
from the same generated script: download the x64 WebView2 standalone
installer (https://go.microsoft.com/fwlink/?linkid=2124701), copy
`installer.nsi` (already patched) to `installer-offline.nsi`, set
`INSTALLWEBVIEW2MODE "offlineInstaller"`, `WEBVIEW2INSTALLERPATH` to the
downloaded file and `OUTFILE "nsis-output-offline.exe"`, then run
`makensis installer-offline.nsi`.
