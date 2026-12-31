/*
 * 外観（ライト・ダーク・端末に合わせる）の判定。描画の前に読み、<html> の class を決める（ちらつき防止）。
 * CSP（script-src 'self'）のため、インラインではなく外部ファイルにする。判定はここだけに書く（lib/theme.ts は読むだけ）。
 */
(function () {
  var KEY = 'hr:theme';
  var THEMES = ['light', 'dark', 'system'];
  var query = window.matchMedia('(prefers-color-scheme: dark)');

  function stored() {
    try {
      var v = window.localStorage.getItem(KEY);
      return THEMES.indexOf(v) >= 0 ? v : 'system';
    } catch {
      return 'system';
    }
  }

  function apply(choice) {
    var pref = THEMES.indexOf(choice) >= 0 ? choice : stored();
    var dark = pref === 'dark' || (pref === 'system' && query.matches);
    document.documentElement.classList.toggle('dark', dark);
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute('content', dark ? '#171717' : '#1f7a38');
  }

  apply();
  if (query.addEventListener)
    query.addEventListener('change', function () {
      apply();
    });
  else if (query.addListener)
    query.addListener(function () {
      apply();
    });
  window.addEventListener('storage', function (e) {
    if (e.key === KEY || e.key === null) apply();
  });
  window.addEventListener('hr:theme', function (e) {
    apply(e.detail);
  });
})();
