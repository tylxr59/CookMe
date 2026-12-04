// Applies the cookbook's theme before the page paints. Loaded as a blocking
// script in <head> on every page. The palette is set in Settings and comes
// from <html data-default-theme>; light or dark follows the device.
(function () {
    var root = document.documentElement;
    var palettes = ['ember', 'basil', 'saffron', 'blueberry', 'plum', 'charcoal'];
    var media = window.matchMedia('(prefers-color-scheme: dark)');

    // Earlier builds saved a per-browser pick; the theme is cookbook-wide now.
    try {
        window.localStorage.removeItem('cookme-palette');
        window.localStorage.removeItem('cookme-mode');
    } catch (error) { /* storage unavailable */ }

    function apply() {
        var palette = root.dataset.defaultTheme;
        root.dataset.palette = palettes.indexOf(palette) >= 0 ? palette : palettes[0];
        root.dataset.scheme = media.matches ? 'dark' : 'light';
        var meta = document.querySelector('meta[name="theme-color"]');
        if (meta && document.body) {
            meta.content = getComputedStyle(document.body).backgroundColor;
        }
    }

    apply();
    media.addEventListener('change', apply);
    document.addEventListener('DOMContentLoaded', apply);

    // Settings previews a palette before it's saved.
    window.CookMeTheme = {
        preview: function (palette) {
            root.dataset.defaultTheme = palette;
            apply();
        }
    };
})();
