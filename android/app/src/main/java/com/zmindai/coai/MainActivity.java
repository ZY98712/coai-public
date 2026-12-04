package com.zmindai.coai;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.DownloadManager;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.media.MediaScannerConnection;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.os.Message;
import android.provider.MediaStore;
import android.speech.tts.TextToSpeech;
import android.speech.tts.UtteranceProgressListener;
import android.util.Base64;
import android.view.Gravity;
import android.view.View;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.MimeTypeMap;
import android.webkit.PermissionRequest;
import android.webkit.URLUtil;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.URISyntaxException;
import java.text.SimpleDateFormat;
import java.util.ArrayList;
import java.util.Date;
import java.util.List;
import java.util.Locale;

import static android.view.ViewGroup.LayoutParams.MATCH_PARENT;
import static android.view.ViewGroup.LayoutParams.WRAP_CONTENT;

/**
 * CoAI for Android: a full-screen WebView on https://chat.zmindai.com.
 * The site itself does everything; this class adds what a bare WebView
 * lacks: file upload, downloads (including blob: files such as PPT export),
 * external links and payment apps, the back key, fullscreen video and a
 * retry screen when offline.
 */
public class MainActivity extends Activity {
    private static final String HOME = BuildConfig.HOME_URL;
    private static final int REQ_FILE = 1;
    private static final int REQ_STORAGE = 2;
    private static final int REQ_MIC = 3;
    private static final int REQ_CAMERA = 4;
    private PermissionRequest pendingMic;
    private Uri pendingCapture;

    // read-aloud for the site (the WebView has no speechSynthesis)
    private TextToSpeech tts;
    private boolean ttsReady;
    private String pendingSpeech;
    private String pendingLang;

    private FrameLayout root;
    private WebView web;
    private View progress;
    private View offline;
    private String hookJs = "";

    private ValueCallback<Uri[]> fileCallback;
    private Runnable pendingStorageAction;
    private View fullscreenView;
    private WebChromeClient.CustomViewCallback fullscreenCallback;
    private int savedUiFlags;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        hookJs = readAsset("hook.js");
        CaptureProvider.cleanUp(this);

        root = new FrameLayout(this);
        web = new WebView(this);
        root.addView(web, new FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT));
        progress = new View(this);
        progress.setBackgroundColor(getColor(R.color.accent));
        progress.setPivotX(0);
        progress.setScaleX(0);
        root.addView(progress, new FrameLayout.LayoutParams(MATCH_PARENT, dp(2)));
        offline = buildOfflineView();
        root.addView(offline, new FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT));
        setContentView(root);

        configureWebView();
        if (savedInstanceState == null || web.restoreState(savedInstanceState) == null) {
            web.loadUrl(HOME);
        }
    }

    private void configureWebView() {
        WebView.setWebContentsDebuggingEnabled(BuildConfig.DEBUG);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setDatabaseEnabled(true);
        s.setSupportMultipleWindows(true);
        s.setJavaScriptCanOpenWindowsAutomatically(true);
        s.setTextZoom(100);
        s.setAllowFileAccess(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        s.setUserAgentString(s.getUserAgentString() + " CoAIApp/" + BuildConfig.VERSION_NAME);
        CookieManager.getInstance().setAcceptCookie(true);

        web.addJavascriptInterface(new Bridge(), "CoAIAndroid");
        web.setWebViewClient(new Client());
        web.setWebChromeClient(new Chrome());
        web.setDownloadListener(this::onDownload);
        web.setOnLongClickListener(v -> onLongPress());
    }

    // ---- Navigation -------------------------------------------------------

    static boolean isSite(Uri uri) {
        if (uri == null || uri.getHost() == null) return false;
        String scheme = uri.getScheme();
        if (!"https".equalsIgnoreCase(scheme) && !"http".equalsIgnoreCase(scheme)) return false;
        String host = uri.getHost().toLowerCase(Locale.ROOT);
        return host.equals("zmindai.com") || host.endsWith(".zmindai.com");
    }

    /** Returns true when the WebView must not load the URL itself. */
    private boolean route(Uri uri) {
        String scheme = uri.getScheme() == null ? "" : uri.getScheme().toLowerCase(Locale.ROOT);
        switch (scheme) {
            case "http":
            case "https":
                if (isSite(uri)) return false;
                openExternal(uri);
                return true;
            case "about":
            case "blob":
            case "data":
            case "javascript":
                return false;
            default:
                openApp(uri.toString());
                return true;
        }
    }

    private void openExternal(Uri uri) {
        if ("qr.alipay.com".equalsIgnoreCase(uri.getHost())) {
            // Open the Alipay app straight on the payment; fall back to the browser.
            Uri app = Uri.parse("alipays://platformapi/startapp?saId=10000007&qrcode="
                    + Uri.encode(uri.toString()));
            if (start(new Intent(Intent.ACTION_VIEW, app))) return;
        }
        if (!start(new Intent(Intent.ACTION_VIEW, uri))) toast("没有可以打开此链接的应用");
    }

    /** alipays:, weixin:, intent:, mailto:, tel: and other app links. */
    private void openApp(String url) {
        try {
            if (url.startsWith("intent:")) {
                Intent intent = Intent.parseUri(url, Intent.URI_INTENT_SCHEME);
                intent.setComponent(null);
                intent.setSelector(null);
                if (start(intent)) return;
                String fallback = intent.getStringExtra("browser_fallback_url");
                if (fallback != null && (fallback.startsWith("https://") || fallback.startsWith("http://"))) {
                    openExternal(Uri.parse(fallback));
                    return;
                }
            } else if (start(new Intent(Intent.ACTION_VIEW, Uri.parse(url)))) {
                return;
            }
        } catch (URISyntaxException ignored) {
            // fall through
        }
        toast("未安装可以打开此链接的应用");
    }

    private boolean start(Intent intent) {
        try {
            intent.addCategory(Intent.CATEGORY_BROWSABLE);
            startActivity(intent);
            return true;
        } catch (ActivityNotFoundException | SecurityException e) {
            return false;
        }
    }

    private class Client extends WebViewClient {
        @Override
        public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            return request.isForMainFrame() && route(request.getUrl());
        }

        @Override
        public void onPageFinished(WebView view, String url) {
            if (isSite(Uri.parse(url))) view.evaluateJavascript(hookJs, null);
            CookieManager.getInstance().flush();
        }

        @Override
        public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
            if (request.isForMainFrame()) offline.setVisibility(View.VISIBLE);
        }
    }

    private class Chrome extends WebChromeClient {
        @Override
        public void onProgressChanged(WebView view, int p) {
            progress.setScaleX(p / 100f);
            progress.setVisibility(p >= 100 ? View.GONE : View.VISIBLE);
        }

        /** target=_blank and window.open(): site pages load here, others go outside. */
        @Override
        public boolean onCreateWindow(WebView view, boolean isDialog, boolean isUserGesture, Message resultMsg) {
            WebView popup = new WebView(MainActivity.this);
            popup.setWebViewClient(new WebViewClient() {
                private boolean handled;

                private void take(WebView w, String url) {
                    if (handled || url == null || url.startsWith("about:")) return;
                    handled = true;
                    Uri uri = Uri.parse(url);
                    if (isSite(uri)) web.loadUrl(url);
                    else route(uri);
                    w.stopLoading();
                    w.post(w::destroy);
                }

                @Override
                public boolean shouldOverrideUrlLoading(WebView w, WebResourceRequest r) {
                    take(w, r.getUrl().toString());
                    return true;
                }

                @Override
                public void onPageStarted(WebView w, String url, Bitmap favicon) {
                    take(w, url);
                }
            });
            ((WebView.WebViewTransport) resultMsg.obj).setWebView(popup);
            resultMsg.sendToTarget();
            return true;
        }

        /** Voice input on the site: the microphone, for the site only. */
        @Override
        public void onPermissionRequest(PermissionRequest request) {
            runOnUiThread(() -> {
                boolean audio = false;
                for (String r : request.getResources()) {
                    if (PermissionRequest.RESOURCE_AUDIO_CAPTURE.equals(r)) audio = true;
                }
                if (!audio || !isSite(request.getOrigin())) {
                    request.deny();
                    return;
                }
                if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
                    request.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                    return;
                }
                if (pendingMic != null) pendingMic.deny();
                pendingMic = request;
                requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, REQ_MIC);
            });
        }

        @Override
        public void onPermissionRequestCanceled(PermissionRequest request) {
            if (pendingMic == request) pendingMic = null;
        }

        @Override
        public boolean onShowFileChooser(WebView view, ValueCallback<Uri[]> callback, FileChooserParams params) {
            if (fileCallback != null) fileCallback.onReceiveValue(null);
            fileCallback = callback;
            // the site's "拍照" button (capture): open the camera directly
            if (params.isCaptureEnabled() && acceptsImages(params.getAcceptTypes()) && openCamera()) {
                return true;
            }
            Intent pick = new Intent(Intent.ACTION_GET_CONTENT);
            pick.addCategory(Intent.CATEGORY_OPENABLE);
            String[] types = mimeTypes(params.getAcceptTypes());
            if (types.length == 1) {
                pick.setType(types[0]);
            } else {
                pick.setType("*/*");
                if (types.length > 1) pick.putExtra(Intent.EXTRA_MIME_TYPES, types);
            }
            if (params.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE) {
                pick.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
            }
            try {
                startActivityForResult(Intent.createChooser(pick, "选择文件"), REQ_FILE);
            } catch (ActivityNotFoundException e) {
                fileCallback = null;
                callback.onReceiveValue(null);
                toast("没有可以选择文件的应用");
            }
            return true;
        }

        @Override
        public void onShowCustomView(View view, CustomViewCallback callback) {
            if (fullscreenView != null) {
                callback.onCustomViewHidden();
                return;
            }
            fullscreenView = view;
            fullscreenCallback = callback;
            view.setBackgroundColor(Color.BLACK);
            root.addView(view, new FrameLayout.LayoutParams(MATCH_PARENT, MATCH_PARENT));
            View decor = getWindow().getDecorView();
            savedUiFlags = decor.getSystemUiVisibility();
            decor.setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN
                    | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                    | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
        }

        @Override
        public void onHideCustomView() {
            exitFullscreen();
        }
    }

    private void exitFullscreen() {
        if (fullscreenView == null) return;
        root.removeView(fullscreenView);
        fullscreenView = null;
        getWindow().getDecorView().setSystemUiVisibility(savedUiFlags);
        if (fullscreenCallback != null) fullscreenCallback.onCustomViewHidden();
        fullscreenCallback = null;
    }

    static boolean acceptsImages(String[] accept) {
        String[] types = mimeTypes(accept);
        if (types.length == 0) return true;
        for (String t : types) {
            if (t.startsWith("image/")) return true;
        }
        return false;
    }

    /** Starts the camera app; false when there is none (the picker is used). */
    private boolean openCamera() {
        String name = "photo-" + new SimpleDateFormat("yyyyMMdd-HHmmss", Locale.ROOT).format(new Date()) + ".jpg";
        Uri out = CaptureProvider.uriFor(name);
        Intent camera = new Intent(MediaStore.ACTION_IMAGE_CAPTURE);
        camera.putExtra(MediaStore.EXTRA_OUTPUT, out);
        camera.addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION | Intent.FLAG_GRANT_READ_URI_PERMISSION);
        camera.setClipData(ClipData.newRawUri("", out));
        try {
            pendingCapture = out;
            startActivityForResult(camera, REQ_CAMERA);
            return true;
        } catch (ActivityNotFoundException | SecurityException e) {
            pendingCapture = null;
            return false;
        }
    }

    static String[] mimeTypes(String[] accept) {
        List<String> out = new ArrayList<>();
        if (accept == null) return new String[0];
        for (String raw : accept) {
            if (raw == null) continue;
            for (String part : raw.split(",")) {
                String t = part.trim().toLowerCase(Locale.ROOT);
                if (t.isEmpty()) continue;
                if (t.startsWith(".")) {
                    t = MimeTypeMap.getSingleton().getMimeTypeFromExtension(t.substring(1));
                    if (t == null) return new String[0]; // unknown extension: allow any file
                }
                if (t.equals("*") || t.equals("*/*")) return new String[0];
                if (!out.contains(t)) out.add(t);
            }
        }
        return out.toArray(new String[0]);
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        if (requestCode == REQ_CAMERA && fileCallback != null) {
            Uri[] shot = null;
            File file = pendingCapture == null ? null
                    : new File(CaptureProvider.dir(this), String.valueOf(pendingCapture.getLastPathSegment()));
            if (resultCode == RESULT_OK && file != null && file.length() > 0) shot = new Uri[]{pendingCapture};
            pendingCapture = null;
            fileCallback.onReceiveValue(shot);
            fileCallback = null;
            return;
        }
        if (requestCode != REQ_FILE || fileCallback == null) return;
        Uri[] result = null;
        if (resultCode == RESULT_OK && data != null) {
            ClipData clip = data.getClipData();
            if (clip != null && clip.getItemCount() > 0) {
                result = new Uri[clip.getItemCount()];
                for (int i = 0; i < result.length; i++) result[i] = clip.getItemAt(i).getUri();
            } else if (data.getData() != null) {
                result = new Uri[]{data.getData()};
            }
        }
        fileCallback.onReceiveValue(result);
        fileCallback = null;
    }

    // ---- Downloads --------------------------------------------------------

    private void onDownload(String url, String userAgent, String disposition, String mime, long length) {
        if (url.startsWith("blob:") || url.startsWith("data:")) {
            saveInPage(url);
            return;
        }
        download(url, URLUtil.guessFileName(url, disposition, mime), mime, userAgent);
    }

    /** Ask the page script to read a blob:/data: URL and hand the bytes back. */
    private void saveInPage(String url) {
        web.evaluateJavascript("window.__coaiSave&&window.__coaiSave(" + JSONObject.quote(url) + ",'')", null);
    }

    private void download(String url, String name, String mime, String userAgent) {
        Uri uri = Uri.parse(url);
        String scheme = uri.getScheme();
        if (!"https".equalsIgnoreCase(scheme) && !"http".equalsIgnoreCase(scheme)) return;
        String fileName = cleanName(name, mime);
        withStorage(() -> {
            try {
                DownloadManager.Request r = new DownloadManager.Request(uri);
                String cookie = CookieManager.getInstance().getCookie(url);
                if (cookie != null) r.addRequestHeader("Cookie", cookie);
                if (userAgent != null) r.addRequestHeader("User-Agent", userAgent);
                String type = mimeFor(fileName, mime);
                if (!type.equals("application/octet-stream")) r.setMimeType(type);
                r.setTitle(fileName);
                r.setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED);
                r.setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, fileName);
                ((DownloadManager) getSystemService(DOWNLOAD_SERVICE)).enqueue(r);
                toast("开始下载：" + fileName);
            } catch (Exception e) {
                toast("下载失败：" + e.getMessage());
            }
        });
    }

    private boolean onLongPress() {
        WebView.HitTestResult hit = web.getHitTestResult();
        int type = hit.getType();
        if (type == WebView.HitTestResult.IMAGE_TYPE && hit.getExtra() != null) {
            offerSaveImage(hit.getExtra());
            return true;
        }
        if (type == WebView.HitTestResult.SRC_IMAGE_ANCHOR_TYPE) {
            Handler h = new Handler(Looper.getMainLooper(), m -> {
                String src = m.getData().getString("src");
                if (src != null) offerSaveImage(src);
                return true;
            });
            web.requestImageRef(h.obtainMessage());
            return true;
        }
        return false;
    }

    private void offerSaveImage(String src) {
        new AlertDialog.Builder(this)
                .setItems(new CharSequence[]{"保存图片"}, (d, which) -> {
                    if (src.startsWith("http://") || src.startsWith("https://")) {
                        download(src, URLUtil.guessFileName(src, null, "image/png"), null,
                                web.getSettings().getUserAgentString());
                    } else {
                        saveInPage(src);
                    }
                })
                .show();
    }

    /** Called by hook.js from the page. */
    private class Bridge {
        @JavascriptInterface
        public void saveBase64(String base64, String name, String mime) {
            runOnUiThread(() -> {
                if (!isSite(Uri.parse(String.valueOf(web.getUrl())))) return;
                String fileName = cleanName(name, mime);
                String type = mimeFor(fileName, mime);
                withStorage(() -> new Thread(() -> {
                    try {
                        Saved saved = saveBytes(fileName, type, Base64.decode(base64, Base64.DEFAULT));
                        runOnUiThread(() -> showSaved(saved));
                    } catch (Exception e) {
                        runOnUiThread(() -> toast("保存失败：" + e.getMessage()));
                    }
                }).start());
            });
        }

        @JavascriptInterface
        public void downloadUrl(String url, String name, String userAgent) {
            runOnUiThread(() -> {
                if (isSite(Uri.parse(String.valueOf(web.getUrl())))) download(url, name, null, userAgent);
            });
        }

        @JavascriptInterface
        public void failed(String message) {
            runOnUiThread(() -> toast("保存失败：" + message));
        }

        /** Read-aloud on the site (utils/speech.ts): the phone's own voice, free. */
        @JavascriptInterface
        public void speak(String text, String lang) {
            runOnUiThread(() -> {
                if (!isSite(Uri.parse(String.valueOf(web.getUrl())))) return;
                speakNow(text, lang);
            });
        }

        @JavascriptInterface
        public void stopSpeaking() {
            runOnUiThread(() -> {
                pendingSpeech = null;
                if (tts != null) tts.stop();
            });
        }
    }

    private void speakNow(String text, String lang) {
        if (text == null || text.trim().isEmpty()) return;
        if (tts == null) {
            pendingSpeech = text;
            pendingLang = lang;
            tts = new TextToSpeech(this, status -> runOnUiThread(() -> {
                ttsReady = status == TextToSpeech.SUCCESS;
                if (!ttsReady) {
                    toast("这台手机没有可用的朗读引擎，可以在系统设置里安装");
                    speechEnded();
                    return;
                }
                tts.setOnUtteranceProgressListener(new UtteranceProgressListener() {
                    @Override
                    public void onStart(String id) {
                    }

                    @Override
                    public void onDone(String id) {
                        if ("coai-last".equals(id)) runOnUiThread(MainActivity.this::speechEnded);
                    }

                    @Override
                    public void onError(String id) {
                        runOnUiThread(MainActivity.this::speechEnded);
                    }
                });
                if (pendingSpeech != null) {
                    String t = pendingSpeech;
                    pendingSpeech = null;
                    speakNow(t, pendingLang);
                }
            }));
            return;
        }
        if (!ttsReady) {
            pendingSpeech = text;
            pendingLang = lang;
            return;
        }
        Locale locale = lang != null && lang.startsWith("zh") ? Locale.SIMPLIFIED_CHINESE : Locale.US;
        int ok = tts.setLanguage(locale);
        if (ok == TextToSpeech.LANG_MISSING_DATA || ok == TextToSpeech.LANG_NOT_SUPPORTED) {
            toast(locale == Locale.SIMPLIFIED_CHINESE ? "手机缺少中文朗读语音，可以在系统设置 → 文字转语音里下载" : "The English voice is missing on this phone");
        }
        tts.setSpeechRate(1.05f);
        tts.stop();
        // pieces under the engine's limit, the last one reports the end
        int max = Math.min(3000, TextToSpeech.getMaxSpeechInputLength() - 1);
        List<String> parts = new ArrayList<>();
        StringBuilder cur = new StringBuilder();
        for (String piece : text.split("(?<=[。！？!?.\\n])")) {
            if (cur.length() + piece.length() > max && cur.length() > 0) {
                parts.add(cur.toString());
                cur.setLength(0);
            }
            if (piece.length() > max) {
                for (int i = 0; i < piece.length(); i += max) parts.add(piece.substring(i, Math.min(piece.length(), i + max)));
            } else {
                cur.append(piece);
            }
        }
        if (cur.length() > 0) parts.add(cur.toString());
        for (int i = 0; i < parts.size(); i++) {
            String id = i == parts.size() - 1 ? "coai-last" : "coai-" + i;
            tts.speak(parts.get(i), TextToSpeech.QUEUE_ADD, null, id);
        }
    }

    /** Tells the page that reading has finished (utils/speech.ts). */
    private void speechEnded() {
        if (web != null) web.evaluateJavascript("window.__coaiSpeechEnd&&window.__coaiSpeechEnd()", null);
    }

    private static class Saved {
        final String name;
        final String mime;
        final Uri uri; // null on Android 9 and older

        Saved(String name, String mime, Uri uri) {
            this.name = name;
            this.mime = mime;
            this.uri = uri;
        }
    }

    /** Writes into the public Download folder. Runs off the UI thread. */
    private Saved saveBytes(String name, String mime, byte[] data) throws IOException {
        if (Build.VERSION.SDK_INT >= 29) {
            ContentResolver cr = getContentResolver();
            ContentValues v = new ContentValues();
            v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
            v.put(MediaStore.MediaColumns.MIME_TYPE, mime);
            v.put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS);
            v.put(MediaStore.MediaColumns.IS_PENDING, 1);
            Uri item = cr.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
            if (item == null) throw new IOException("无法创建文件");
            try (OutputStream out = cr.openOutputStream(item)) {
                if (out == null) throw new IOException("无法写入文件");
                out.write(data);
            } catch (IOException e) {
                cr.delete(item, null, null);
                throw e;
            }
            v.clear();
            v.put(MediaStore.MediaColumns.IS_PENDING, 0);
            cr.update(item, v, null, null);
            String actual = name; // MediaStore renames duplicates to "name (1).ext"
            try (Cursor c = cr.query(item, new String[]{MediaStore.MediaColumns.DISPLAY_NAME}, null, null, null)) {
                if (c != null && c.moveToFirst()) actual = c.getString(0);
            }
            return new Saved(actual, mime, item);
        }
        File dir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS);
        if (!dir.exists() && !dir.mkdirs()) throw new IOException("无法创建下载目录");
        File file = unique(dir, name);
        try (FileOutputStream out = new FileOutputStream(file)) {
            out.write(data);
        }
        MediaScannerConnection.scanFile(this, new String[]{file.getAbsolutePath()}, new String[]{mime}, null);
        return new Saved(file.getName(), mime, null);
    }

    private void showSaved(Saved saved) {
        if (saved.uri == null) {
            toast("已保存到「下载」文件夹：" + saved.name);
            return;
        }
        new AlertDialog.Builder(this)
                .setMessage("已保存到「下载」文件夹：\n" + saved.name)
                .setPositiveButton("打开", (d, w) -> {
                    Intent open = new Intent(Intent.ACTION_VIEW);
                    open.setDataAndType(saved.uri, saved.mime);
                    open.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
                    try {
                        startActivity(open);
                    } catch (ActivityNotFoundException e) {
                        toast("没有可以打开此文件的应用");
                    }
                })
                .setNegativeButton("好", null)
                .show();
    }

    private void withStorage(Runnable action) {
        if (Build.VERSION.SDK_INT >= 29
                || checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) == PackageManager.PERMISSION_GRANTED) {
            action.run();
            return;
        }
        pendingStorageAction = action;
        requestPermissions(new String[]{Manifest.permission.WRITE_EXTERNAL_STORAGE}, REQ_STORAGE);
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] results) {
        super.onRequestPermissionsResult(requestCode, permissions, results);
        if (requestCode == REQ_MIC) {
            PermissionRequest request = pendingMic;
            pendingMic = null;
            if (request == null) return;
            if (results.length > 0 && results[0] == PackageManager.PERMISSION_GRANTED) {
                request.grant(new String[]{PermissionRequest.RESOURCE_AUDIO_CAPTURE});
            } else {
                request.deny();
                toast("需要麦克风权限才能语音输入，可以在 设置 → 应用 → CoAI → 权限 里打开");
            }
            return;
        }
        if (requestCode != REQ_STORAGE) return;
        Runnable action = pendingStorageAction;
        pendingStorageAction = null;
        if (action != null && results.length > 0 && results[0] == PackageManager.PERMISSION_GRANTED) {
            action.run();
        } else {
            toast("需要存储权限才能保存文件");
        }
    }

    static String cleanName(String name, String mime) {
        String n = name == null ? "" : name.replaceAll("[\\\\/:*?\"<>|\\p{Cntrl}]", "_").trim();
        while (n.startsWith(".")) n = n.substring(1);
        if (n.isEmpty()) {
            n = "CoAI-" + new SimpleDateFormat("yyyyMMdd-HHmmss", Locale.ROOT).format(new Date());
        }
        int dot = n.lastIndexOf('.');
        if (dot < 0 && mime != null && !mime.isEmpty()) {
            String ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(baseMime(mime));
            if (ext != null) n += "." + ext;
            dot = n.lastIndexOf('.');
        }
        if (n.length() > 120) {
            String ext = dot > 0 && n.length() - dot <= 10 ? n.substring(dot) : "";
            n = n.substring(0, 120 - ext.length()) + ext;
        }
        return n;
    }

    static String mimeFor(String name, String mime) {
        String m = mime == null ? "" : baseMime(mime);
        if (!m.isEmpty() && !m.equals("application/octet-stream")) return m;
        int dot = name.lastIndexOf('.');
        if (dot >= 0) {
            String guess = MimeTypeMap.getSingleton()
                    .getMimeTypeFromExtension(name.substring(dot + 1).toLowerCase(Locale.ROOT));
            if (guess != null) return guess;
        }
        return "application/octet-stream";
    }

    private static String baseMime(String mime) {
        return mime.split(";")[0].trim().toLowerCase(Locale.ROOT);
    }

    static File unique(File dir, String name) {
        File f = new File(dir, name);
        if (!f.exists()) return f;
        int dot = name.lastIndexOf('.');
        String base = dot > 0 ? name.substring(0, dot) : name;
        String ext = dot > 0 ? name.substring(dot) : "";
        for (int i = 1; ; i++) {
            f = new File(dir, base + " (" + i + ")" + ext);
            if (!f.exists()) return f;
        }
    }

    // ---- Screen and lifecycle ---------------------------------------------

    private View buildOfflineView() {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setBackgroundColor(getColor(R.color.page));
        box.setClickable(true);
        box.setPadding(dp(32), 0, dp(32), 0);

        TextView title = new TextView(this);
        title.setText("无法连接到 CoAI");
        title.setTextSize(18);
        title.setGravity(Gravity.CENTER);
        box.addView(title, new LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT));

        TextView hint = new TextView(this);
        hint.setText("请检查网络连接后重试");
        hint.setTextSize(14);
        hint.setAlpha(0.6f);
        hint.setGravity(Gravity.CENTER);
        hint.setPadding(0, dp(8), 0, dp(24));
        box.addView(hint, new LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT));

        Button retry = new Button(this);
        retry.setText("重试");
        retry.setOnClickListener(v -> {
            box.setVisibility(View.GONE);
            if (web.getUrl() == null || !isSite(Uri.parse(web.getUrl()))) web.loadUrl(HOME);
            else web.reload();
        });
        box.addView(retry, new LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT));

        box.setVisibility(View.GONE);
        return box;
    }

    @Override
    public void onBackPressed() {
        if (fullscreenView != null) {
            exitFullscreen();
            return;
        }
        if (offline.getVisibility() == View.VISIBLE) {
            moveTaskToBack(true);
            return;
        }
        web.evaluateJavascript("window.__coaiBack?window.__coaiBack():false", value -> {
            if ("true".equals(value)) return;
            if (web.canGoBack()) web.goBack();
            else moveTaskToBack(true); // keep the page (and a running reply) alive
        });
    }

    @Override
    protected void onResume() {
        super.onResume();
        web.onResume();
    }

    @Override
    protected void onPause() {
        web.onPause();
        CookieManager.getInstance().flush();
        super.onPause();
    }

    @Override
    protected void onSaveInstanceState(Bundle outState) {
        super.onSaveInstanceState(outState);
        web.saveState(outState);
    }

    @Override
    protected void onDestroy() {
        if (tts != null) {
            tts.stop();
            tts.shutdown();
            tts = null;
        }
        root.removeView(web);
        web.destroy();
        super.onDestroy();
    }

    private String readAsset(String name) {
        try (InputStream in = getAssets().open(name)) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buf = new byte[8192];
            int n;
            while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
            return out.toString("UTF-8");
        } catch (IOException e) {
            return "";
        }
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private void toast(String text) {
        Toast.makeText(this, text, Toast.LENGTH_SHORT).show();
    }
}
