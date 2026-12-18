// 会話のトップページ (/p/<session>/) を、会話の中身 (panel・状況・ページ・リンク) が
// 変わったら読み直す。
//
// serve の /_/events/<session> (Server-Sent Events) が会話の版を送ってくる。描いたときの
// 版 (data-version) と違う版を受けたら、同じ URL を引き直して <main> の中身だけを差し替える
// (ページ全体を読み直さないので、スクロールの位置が保たれ、画面がちらつかない)。
// EventSource の無いブラウザでは /_/version/<session> を 5 秒ごとに引く。
//
// panel の節と行の開け閉め (<details data-key>) は、ユーザーが手で開け閉めしたものを
// sessionStorage に覚え、差し替えた後に戻す (書き手が畳んだ節も、ユーザーが開けていれば
// 開いたまま)。メモの「コピー」も、ここで受ける。
//
// インラインに書かないのは CSP を緩めないため (lightbox.js と同じ)。
(function () {
  var live = document.querySelector("[data-live]");
  if (!live) return; // 会話のトップページでない
  var dir = live.getAttribute("data-live");
  var known = live.getAttribute("data-version") || "";
  var storeKey = "cc-pages.toggles." + dir;
  var applying = false; // 自分で開け閉めしている間は、手の開け閉めとして覚えない

  function loadToggles() {
    try {
      return JSON.parse(sessionStorage.getItem(storeKey) || "{}") || {};
    } catch (e) {
      return {};
    }
  }
  function saveToggles(t) {
    try {
      sessionStorage.setItem(storeKey, JSON.stringify(t));
    } catch (e) {
      /* 覚えられなくても読み直しは続ける */
    }
  }

  // applyToggles は覚えた開け閉めを、今の <details data-key> に戻す。
  function applyToggles() {
    var t = loadToggles();
    applying = true;
    var els = document.querySelectorAll("main details[data-key]");
    for (var i = 0; i < els.length; i++) {
      var k = els[i].getAttribute("data-key");
      if (Object.prototype.hasOwnProperty.call(t, k) && els[i].open !== t[k]) els[i].open = t[k];
    }
    // toggle の知らせは後から (非同期に) 来るので、それが過ぎてから外す
    setTimeout(function () {
      applying = false;
    }, 0);
  }

  // toggle は泡立たないので、capture で document に受ける。
  document.addEventListener(
    "toggle",
    function (ev) {
      var el = ev.target;
      if (applying || !el.getAttribute || !el.hasAttribute("data-key")) return;
      var t = loadToggles();
      t[el.getAttribute("data-key")] = el.open;
      saveToggles(t);
    },
    true
  );

  var state = live.querySelector(".live-state");
  function setState(text, cls) {
    var cur = document.querySelector("[data-live] .live-state");
    if (cur) {
      cur.textContent = text;
      cur.className = "live-state " + (cls || "");
      cur.parentNode.hidden = false;
    }
  }

  var busy = false;
  var again = false;
  function refresh() {
    if (busy) {
      again = true;
      return;
    }
    busy = true;
    fetch(location.href, { cache: "no-store", headers: { Accept: "text/html" } })
      .then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.text();
      })
      .then(function (text) {
        var doc = new DOMParser().parseFromString(text, "text/html");
        var next = doc.querySelector("main");
        var cur = document.querySelector("main");
        if (!next || !cur) throw new Error("main が無い");
        var x = window.scrollX;
        var y = window.scrollY;
        cur.innerHTML = next.innerHTML;
        if (doc.title) document.title = doc.title;
        var nl = document.querySelector("[data-live]");
        if (nl) known = nl.getAttribute("data-version") || known;
        applyToggles();
        window.scrollTo(x, y);
        setState("自動更新 " + clock(), "live-ok");
      })
      .catch(function () {
        // 差し替えられなければ、ページごと読み直す
        location.reload();
      })
      .then(function () {
        busy = false;
        if (again) {
          again = false;
          refresh();
        }
      });
  }

  function clock() {
    var d = new Date();
    function p(n) {
      return (n < 10 ? "0" : "") + n;
    }
    return p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
  }

  function onVersion(v) {
    if (v === "" || v === known) return;
    known = v;
    refresh();
  }

  var url = "/_/events/" + encodeURIComponent(dir);
  if (window.EventSource) {
    var es = new EventSource(url);
    es.addEventListener("version", function (ev) {
      setState("自動更新", "live-ok");
      onVersion(ev.data);
    });
    es.onerror = function () {
      // EventSource は自分でつなぎ直す (serve の retry の間)
      setState("serve とつながっていない (つなぎ直し中)", "live-warn");
    };
  } else {
    setInterval(function () {
      fetch("/_/version/" + encodeURIComponent(dir), { cache: "no-store" })
        .then(function (r) {
          return r.ok ? r.text() : "";
        })
        .then(function (t) {
          onVersion(t.trim());
        })
        .catch(function () {});
    }, 5000);
    setState("自動更新 (5 秒ごと)", "live-ok");
  }

  // メモの「コピー」。navigator.clipboard は localhost (127.0.0.1) なら使える。
  document.addEventListener("click", function (ev) {
    var b = ev.target.closest && ev.target.closest("button[data-copy]");
    if (!b || !navigator.clipboard) return;
    navigator.clipboard.writeText(b.getAttribute("data-copy")).then(
      function () {
        flash(b, "写した");
      },
      function () {
        flash(b, "写せない");
      }
    );
  });
  function flash(b, text) {
    var old = b.textContent;
    b.textContent = text;
    setTimeout(function () {
      b.textContent = old;
    }, 1500);
  }

  applyToggles();
  if (state) state.parentNode.hidden = false;
})();
