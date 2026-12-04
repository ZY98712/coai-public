// Injected into chat.zmindai.com by the CoAI Android app after each page load.
(function () {
  if (window.__coaiHooked) return;
  window.__coaiHooked = true;
  var bridge = window.CoAIAndroid;
  if (!bridge) return;

  // Android WebView cannot save blob:/data: downloads on its own. Keep the
  // Blob behind each object URL so a download still works when the page
  // revokes the URL right after clicking (pptxgenjs does so after 100 ms).
  var blobs = new Map();
  var create = URL.createObjectURL;
  var revoke = URL.revokeObjectURL;
  URL.createObjectURL = function (obj) {
    var url = create.apply(URL, arguments);
    if (obj instanceof Blob) blobs.set(url, obj);
    return url;
  };
  URL.revokeObjectURL = function (url) {
    setTimeout(function () {
      blobs.delete(url);
    }, 60000);
    return revoke.apply(URL, arguments);
  };

  function save(href, name) {
    var blob = blobs.get(href);
    var ready = blob
      ? Promise.resolve(blob)
      : fetch(href).then(function (r) {
          return r.blob();
        });
    ready
      .then(function (b) {
        var reader = new FileReader();
        reader.onload = function () {
          var s = String(reader.result);
          bridge.saveBase64(s.slice(s.indexOf(",") + 1), name || "", b.type || "");
        };
        reader.onerror = function () {
          bridge.failed(String(reader.error));
        };
        reader.readAsDataURL(b);
      })
      .catch(function (e) {
        bridge.failed(String((e && e.message) || e));
      });
  }
  window.__coaiSave = save;

  // <a download> links, clicked by the user or by script (a.click()).
  function intercept(a) {
    if (!a || !a.hasAttribute || !a.hasAttribute("download")) return false;
    var href = a.href || "";
    var name = a.getAttribute("download") || "";
    if (/^(blob|data):/i.test(href)) {
      save(href, name);
      return true;
    }
    if (/^https?:/i.test(href)) {
      bridge.downloadUrl(href, name, navigator.userAgent);
      return true;
    }
    return false;
  }

  var click = HTMLAnchorElement.prototype.click;
  HTMLAnchorElement.prototype.click = function () {
    if (intercept(this)) return;
    return click.apply(this, arguments);
  };
  document.addEventListener("click", function (e) {
    if (e.defaultPrevented) return;
    var a = e.target && e.target.closest ? e.target.closest("a[download]") : null;
    if (a && intercept(a)) e.preventDefault();
  });

  // Back key: close an open dialog, drawer or menu before leaving the page.
  window.__coaiBack = function () {
    var open = document.querySelector(
      '[role="dialog"][data-state="open"],[role="alertdialog"][data-state="open"],[role="menu"][data-state="open"],[role="listbox"][data-state="open"]',
    );
    if (!open) return false;
    open.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "Escape",
        code: "Escape",
        keyCode: 27,
        which: 27,
        bubbles: true,
        cancelable: true,
      }),
    );
    return true;
  };
})();
