/* Fullscreen and viewport negotiation are progressive enhancements. */
let gameSocket = null, requestedViewport = '', viewportTimer;
function desiredViewport(w, h) {
    const target = w > 1000 ? 46 : (w > h ? 27 : 30);
    const tile = Math.max(target, w / 32, h / 32);
    return { rows: Math.max(8, Math.min(32, Math.floor(h / tile))), columns: Math.max(8, Math.min(32, Math.floor(w / tile))) };
}
function syncGameViewport() {
    const page = document.querySelector('.play-page');
    if (!page) return;
    page.style.setProperty('--play-height', `${window.visualViewport?.height || window.innerHeight}px`);
    resizeCanvas();
    clearTimeout(viewportTimer);
    viewportTimer = setTimeout(() => {
        const screen = document.getElementById('screen');
        if (!gameSocket || !screen || !document.querySelector('.play-page')) return;
        const rect = screen.getBoundingClientRect();
        const viewport = desiredViewport(rect.width, rect.height);
        const key = `${viewport.rows},${viewport.columns}`;
        if (key === requestedViewport) return;
        requestedViewport = key;
        gameSocket.send(JSON.stringify({eventname:'viewport', ...viewport}));
    }, 120);
    updateFullscreenControl();
}
// iPhone Safari only supports fullscreen for <video>; iPadOS before 16.4 needs
// the webkit-prefixed API. Show the control only where it can work.
const fullscreenElement = () => document.fullscreenElement || document.webkitFullscreenElement;
const fullscreenSupported = () => !!(document.fullscreenEnabled || document.webkitFullscreenEnabled);
const runningStandalone = () => !!(window.matchMedia?.('(display-mode: standalone)').matches || navigator.standalone);
async function toggleGameFullscreen() {
    const target = document.documentElement;
    try {
        if (fullscreenElement()) await (document.exitFullscreen ? document.exitFullscreen() : document.webkitExitFullscreen());
        else if (target.requestFullscreen) await target.requestFullscreen();
        else if (target.webkitRequestFullscreen) target.webkitRequestFullscreen();
        else { showGameNotice('Fullscreen is unavailable here. Add Bloopworld to your Home Screen for more room.'); return; }
    } catch (_) { showGameNotice('Fullscreen could not open. You can keep playing in this view.'); }
    syncGameViewport();
}
function updateFullscreenControl() {
    const button = document.getElementById('fullscreen-toggle');
    if (!button) return;
    button.hidden = !fullscreenSupported();
    const active = !!fullscreenElement();
    button.setAttribute('aria-label',active?'Exit fullscreen':'Enter fullscreen');
    button.setAttribute('aria-pressed',String(active));
    button.title=active?'Exit fullscreen':'Fullscreen';
}
// Where fullscreen cannot work, suggest the Home Screen once per device.
function offerHomeScreenOnce() {
    if (fullscreenSupported() || runningStandalone() || !window.matchMedia?.('(pointer: coarse)').matches) return;
    try {
        if (localStorage.getItem('bloop-home-screen-tip')) return;
        localStorage.setItem('bloop-home-screen-tip', '1');
    } catch (_) { return; }
    showGameNotice('Tip: add Bloopworld to your Home Screen to play without the browser bars.', 6000);
}
let gameNoticeTimer;
function showGameNotice(text, ms = 4000) {
    const target=document.getElementById('bottom_text');
    if (!target) return;
    target.textContent=text; target.hidden=false;
    clearTimeout(gameNoticeTimer);
    gameNoticeTimer = setTimeout(() => {
        const current = document.getElementById('bottom_text');
        if (current && current.textContent === text) { current.textContent=''; current.hidden=true; }
    }, ms);
}
document.addEventListener('htmx:wsAfterMessage', e => {
    if (e.target.id !== 'controls') return;
    gameSocket=e.detail.socketWrapper;
    if (document.getElementById('page')?.dataset.shell !== 'responsive') return;
    const notice=document.getElementById("bottom_text");
    if (notice) notice.hidden=!notice.textContent.trim();
    if (!requestedViewport) { syncGameViewport(); offerHomeScreenOnce(); }
});
document.addEventListener('htmx:wsOpen', e => {
    if (e.target.id !== 'controls') return;
    requestedViewport='';
    const status=document.getElementById('connection-state'); if(status) status.textContent='';
});
document.addEventListener('htmx:wsClose', e => {
    if (e.target.id !== 'controls') return;
    gameSocket=null; requestedViewport='';
    const status=document.getElementById('connection-state'); if(status) status.textContent='Connection lost. Reconnecting…';
});
document.addEventListener('htmx:afterSwap', syncGameViewport);
document.addEventListener('htmx:oobAfterSwap', e => {
    if (e.target.id === 'modal_background') document.querySelector('#modal_menu a')?.focus();
});
window.addEventListener('resize',syncGameViewport);
window.visualViewport?.addEventListener('resize',syncGameViewport);
document.addEventListener('fullscreenchange',syncGameViewport);
document.addEventListener('webkitfullscreenchange',syncGameViewport);

// Long presses on the board must not start text selection or the iOS callout.
const elementOf = target => target?.nodeType === 1 ? target : target?.parentElement;
document.addEventListener('selectstart', e => {
    const el = elementOf(e.target);
    if (el?.closest('#page[data-shell]') && !el.closest('input,textarea')) e.preventDefault();
});
document.addEventListener('contextmenu', e => {
    if (elementOf(e.target)?.closest('#page[data-shell] #screen, #page[data-shell] .container, #page[data-shell] .play-hud')) e.preventDefault();
});
document.addEventListener('touchstart', e => {
    if (elementOf(e.target)?.closest('.play-page #screen')) e.preventDefault();
}, { passive: false });
document.addEventListener('keydown', e => {
    if (!document.querySelector('.play-page')) return;
    if (e.target.matches('input:not([type=hidden]),textarea,select,[contenteditable=true]')) { e.stopPropagation(); return; }
    const modal = document.getElementById('modal_menu');
    if (modal && e.key === 'Tab') {
        const links = [...modal.querySelectorAll('a,button,[tabindex="0"]')];
        if (links.length) {
            const index = links.indexOf(document.activeElement);
            const next = (index + (e.shiftKey ? -1 : 1) + links.length) % links.length;
            e.preventDefault(); links[next].focus();
        }
    }
    if (['ArrowUp','ArrowDown','ArrowLeft','ArrowRight',' '].includes(e.key)) e.preventDefault();
}, true);

function openGameMenu() {
    gameSocket?.send(JSON.stringify({eventname:document.querySelector('.modal_bg')?'menuOff':'menuOn'}));
}
