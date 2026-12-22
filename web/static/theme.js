// Apply the device preference or a browser override before the first paint.
// Light and Dark use the shared cookbook palette. Hollow has its own colors.
(function () {
    const root = document.documentElement;
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    const key = 'cookme:appearance';
    let mode;
    try {
        mode = localStorage.getItem(key);
    } catch { /* Storage can be disabled. */ }

    function apply() {
        const scheme = media.matches ? 'dark' : 'light';
        const selected = ['light', 'dark', 'hollow'].includes(mode) ? mode : scheme;
        root.dataset.palette = selected === 'hollow' ? 'hollow' : root.dataset.defaultTheme;
        root.dataset.scheme = selected === 'light' ? 'light' : 'dark';
        document.querySelectorAll('[data-mode]').forEach(button => {
            button.setAttribute('aria-pressed', String(button.dataset.mode === selected));
        });
        const follow = document.getElementById('follow-device');
        if (follow) follow.checked = !mode;
        const meta = document.querySelector('meta[name="theme-color"]');
        if (meta && document.body) meta.content = getComputedStyle(document.body).backgroundColor;
    }

    apply();
    media.addEventListener('change', apply);
    document.addEventListener('DOMContentLoaded', () => {
        apply();
        document.getElementById('follow-device')?.addEventListener('change', event => {
            mode = event.target.checked ? null : root.dataset.scheme;
            try {
                if (mode) localStorage.setItem(key, mode);
                else localStorage.removeItem(key);
            } catch { /* This tab only. */ }
            apply();
        });
        document.querySelectorAll('[data-mode]').forEach(button => {
            button.addEventListener('click', () => {
                mode = button.dataset.mode;
                try { localStorage.setItem(key, mode); } catch { /* This tab only. */ }
                apply();
            });
        });
    });

    // A settings preview must show the chosen palette even in Hollow.
    window.GrubmoireTheme = {
        preview(palette) {
            if (mode === 'hollow') mode = 'dark';
            root.dataset.defaultTheme = palette;
            apply();
        }
    };
})();
