# CoAI for Android

A small native app (no libraries, ~130 KB) that opens https://chat.zmindai.com
in a full-screen WebView, so login, points and site updates are shared with
the website and need no new release. `MainActivity` adds what a bare WebView
lacks:

- file upload (system file picker, multiple files); the site's "拍照"
  button opens the camera directly (`CaptureProvider`: the photo goes to
  the app's cache, no storage or camera permission), since 1.0.2
- read-aloud with the phone's text-to-speech (the WebView has no
  `speechSynthesis`): `CoAIAndroid.speak(text, lang)` / `stopSpeaking()`,
  which calls `window.__coaiSpeechEnd()` when done, since 1.0.2
- the microphone for voice input on the site (asked the first time, granted
  to zmindai.com pages only)
- downloads: http(s) files go through the system download manager; files the
  page builds itself (blob:/data:, e.g. PPT export, saved chats, QR codes) are
  handed over by `assets/hook.js` and saved to the Download folder
- long-press an image to save it
- links to other sites, `alipays:`/`weixin:`/`intent:` links and
  `qr.alipay.com` payments open the browser or the matching app
- back key closes an open dialog first, then goes back, then leaves the app
  running in the background
- fullscreen video and a retry screen when the network is down

Light/dark follows the phone setting, and the site's `prefers-color-scheme`
follows it too.

## Build

Needs JDK 17+ and the Android SDK (`platforms;android-34`, `build-tools;34.0.0`).

    export ANDROID_HOME=/path/to/android-sdk
    export COAI_SIGNING=/path/to/keystore.properties
    ./gradlew assembleRelease

`keystore.properties` (never commit it) holds:

    storeFile=/path/to/coai-release.jks
    storePassword=...
    keyAlias=coai
    keyPassword=...

The APK is written to `app/build/outputs/apk/release/app-release.apk`.
Updates must be signed with the same keystore and use a higher `versionCode`
in `app/build.gradle`, or phones refuse to install them over the old app.
