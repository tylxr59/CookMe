// Setup wizard steps, copy buttons, and confirmations for the setup and
// settings pages. Without JavaScript the wizard shows every step at once.
(function () {
    document.querySelectorAll('[data-copy]').forEach(button => {
        button.addEventListener('click', async () => {
            const source = document.getElementById(button.dataset.copy);
            try {
                await navigator.clipboard.writeText(source.textContent.trim());
                button.textContent = 'Copied';
            } catch (error) {
                // Clipboard needs HTTPS; fall back to selecting the text.
                const range = document.createRange();
                range.selectNodeContents(source);
                const selection = window.getSelection();
                selection.removeAllRanges();
                selection.addRange(range);
                button.textContent = 'Press Ctrl+C';
            }
            setTimeout(() => { button.textContent = 'Copy'; }, 2000);
        });
    });

    document.querySelectorAll('form[data-confirm]').forEach(form => {
        form.addEventListener('submit', event => {
            if (!confirm(form.dataset.confirm)) event.preventDefault();
        });
    });

    // Picking a theme previews it right away; Save keeps it.
    document.querySelectorAll('.theme-select input[name="theme"]').forEach(input => {
        input.addEventListener('change', () => {
            if (window.GrubmoireTheme) window.GrubmoireTheme.preview(input.value);
        });
    });

    const wizard = document.querySelector('.wizard');
    if (!wizard) return;
    wizard.classList.add('js');
    const steps = [...wizard.querySelectorAll('.step-fields')];
    const markers = [...wizard.querySelectorAll('.steps li')];
    const back = wizard.querySelector('[data-back]');
    const next = wizard.querySelector('[data-next]');
    const finish = wizard.querySelector('[data-finish]');
    const field = name => wizard.elements[name];
    const accountFields = ['username', 'password', 'confirm'];
    let current = Math.min(Math.max(Number(wizard.dataset.start) || 1, 1), steps.length);

    function needsAccount() {
        return wizard.querySelector('input[name="access"]:checked').value !== 'open';
    }

    function syncReveal() {
        wizard.querySelectorAll('[data-when="account"]').forEach(element => {
            element.hidden = !needsAccount();
        });
    }

    function show(step, focus) {
        current = step;
        steps.forEach((element, index) => { element.hidden = index + 1 !== step; });
        markers.forEach((marker, index) => {
            marker.classList.toggle('active', index + 1 === step);
            marker.classList.toggle('done', index + 1 < step);
        });
        back.hidden = step === 1;
        next.hidden = step === steps.length;
        finish.hidden = step !== steps.length;
        if (focus) {
            const input = steps[step - 1].querySelector('input:not([type="hidden"]):not([type="radio"])');
            if (input && !input.closest('[hidden]')) input.focus();
        }
    }

    // Browser validation, one step at a time.
    function valid(step) {
        field('confirm').setCustomValidity('');
        let inputs = [];
        if (step === 1) {
            inputs = [field('name')];
        } else if (step === 2 && needsAccount()) {
            accountFields.forEach(name => { field(name).required = true; });
            if (field('password').value !== field('confirm').value) {
                field('confirm').setCustomValidity("The passwords don't match.");
            }
            inputs = accountFields.map(field);
        } else if (step === 3) {
            inputs = [field('getme_url')];
        }
        for (const input of inputs) {
            if (!input.checkValidity()) {
                input.reportValidity();
                return false;
            }
        }
        return true;
    }

    wizard.addEventListener('change', event => {
        if (event.target.name === 'access') {
            accountFields.forEach(name => { field(name).required = false; });
            syncReveal();
        }
    });
    next.addEventListener('click', () => { if (valid(current)) show(current + 1, true); });
    back.addEventListener('click', () => show(current - 1, true));
    wizard.addEventListener('keydown', event => {
        // Enter moves forward instead of submitting from an early step.
        if (event.key === 'Enter' && event.target.tagName === 'INPUT' && current < steps.length) {
            event.preventDefault();
            next.click();
        }
    });
    wizard.addEventListener('submit', event => {
        for (let step = 1; step <= steps.length; step++) {
            if (!valid(step)) {
                event.preventDefault();
                show(step, false);
                valid(step);
                return;
            }
        }
        finish.disabled = true;
        finish.textContent = field('getme_url').value.trim() ? 'Checking getme…' : 'Finishing…';
    });

    syncReveal();
    show(current, false);
})();
