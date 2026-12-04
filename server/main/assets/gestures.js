/* Touch gestures for the responsive shell (manifest.client.touch = "gestures").
 *
 *   swipe              one step
 *   swipe and hold     keep stepping; slide to turn without lifting
 *   tap                power
 *   two-finger swipe   boost step (and boost run when held)
 *
 * Every step fires the moment the finger crosses the movement threshold, never
 * on release, and taps fire on release without waiting to rule out a double
 * tap. The game already waits on the server for every move, so gestures must
 * add no client-side delay. Inputs reuse the hidden touch buttons' `fire`
 * bindings, so the websocket protocol is unchanged.
 */
const GESTURE_STEP_PX = 14;
const GESTURE_TAP_MS = 250;
const GESTURE_REPEAT_DELAY_MS = 220; // matches the touch-button repeater
const GESTURE_REPEAT_MS = 55;        // the server accepts one move per 40ms

function createGestureRecognizer(emit, clock = {
    setTimeout: (fn, ms) => setTimeout(fn, ms), clearTimeout: id => clearTimeout(id),
    setInterval: (fn, ms) => setInterval(fn, ms), clearInterval: id => clearInterval(id),
    now: () => performance.now(),
}) {
    const fingers = new Set();
    let primary = null, anchor = null, direction = null, boost = false, moved = false, startedAt = 0;
    let delayTimer, repeatTimer;

    const stopRepeat = () => {
        clock.clearTimeout(delayTimer); clock.clearInterval(repeatTimer);
        delayTimer = repeatTimer = undefined;
    };
    const step = () => emit(boost ? direction.toUpperCase() : direction);
    const reset = () => {
        stopRepeat(); fingers.clear();
        primary = anchor = direction = null; boost = moved = false;
    };

    return {
        down(id, x, y) {
            fingers.add(id);
            if (primary === null) {
                primary = id; anchor = { x, y }; startedAt = clock.now();
                return;
            }
            // A second finger before the first step turns this into a boost gesture.
            if (!moved) boost = true;
        },
        move(id, x, y) {
            if (id !== primary) return;
            const dx = x - anchor.x, dy = y - anchor.y;
            if (Math.hypot(dx, dy) < GESTURE_STEP_PX) return;
            // The anchor follows the finger, so reversing or turning only needs
            // another threshold of travel in the new direction.
            anchor = { x, y };
            moved = true;
            const next = Math.abs(dx) > Math.abs(dy) ? (dx > 0 ? 'd' : 'a') : (dy > 0 ? 's' : 'w');
            if (next === direction) return;
            direction = next;
            stopRepeat();
            step();
            delayTimer = clock.setTimeout(() => { repeatTimer = clock.setInterval(step, GESTURE_REPEAT_MS); }, GESTURE_REPEAT_DELAY_MS);
        },
        up(id) {
            if (!fingers.delete(id) || id !== primary) return;
            const tap = !moved && !boost && clock.now() - startedAt < GESTURE_TAP_MS;
            reset();
            if (tap) emit('power');
        },
        cancel: reset,
        active: () => primary !== null,
    };
}

const GESTURE_INPUTS = {
    w: 'but-w', a: 'but-a', s: 'but-s', d: 'but-d',
    W: 'but-wShift', A: 'but-aShift', S: 'but-sShift', D: 'but-dShift',
    power: 'but-space',
};

function fireGestureInput(action) {
    if (document.hidden || document.querySelector('.modal_bg')) return;
    document.getElementById(GESTURE_INPUTS[action])?.dispatchEvent(new CustomEvent('fire', { bubbles: true }));
}

const gestureRecognizer = createGestureRecognizer(fireGestureInput);
const gestureTarget = e => (e.target?.nodeType === 1 ? e.target : e.target?.parentElement);
const onGestureSurface = e => e.pointerType !== 'mouse' && !!gestureTarget(e)?.closest('.play-page[data-touch="gestures"] #screen');

// Delegated listeners: the server replaces #screen when the camera resets, and
// touch pointers stay targeted at the element they started on.
document.addEventListener('pointerdown', e => {
    if (!onGestureSurface(e)) return;
    e.preventDefault();
    gestureRecognizer.down(e.pointerId, e.clientX, e.clientY);
});
document.addEventListener('pointermove', e => {
    if (e.pointerType !== 'mouse' && gestureRecognizer.active()) gestureRecognizer.move(e.pointerId, e.clientX, e.clientY);
});
document.addEventListener('pointerup', e => { if (gestureRecognizer.active()) gestureRecognizer.up(e.pointerId); });
document.addEventListener('pointercancel', () => gestureRecognizer.cancel());
document.addEventListener('visibilitychange', () => gestureRecognizer.cancel());
window.addEventListener('blur', () => gestureRecognizer.cancel());

// Explain the gestures once per device.
let gestureTipChecked = false;
document.addEventListener('htmx:wsAfterMessage', e => {
    if (gestureTipChecked || e.target.id !== 'controls' || !document.querySelector('.play-page[data-touch="gestures"]')) return;
    gestureTipChecked = true;
    try {
        if (localStorage.getItem('bloop-gesture-tip')) return;
        localStorage.setItem('bloop-gesture-tip', '1');
    } catch (_) { return; }
    showGameNotice('Swipe to move · hold to keep going · tap for Power · two-finger swipe to Boost', 7000);
});
