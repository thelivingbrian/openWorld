const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

// A recognizer wired to a manual clock so timing is deterministic.
function harness() {
    let now = 0, nextId = 1;
    const timers = new Map(), emitted = [];
    const clock = {
        now: () => now,
        setTimeout: (fn, ms) => { const id = nextId++; timers.set(id, { fn, at: now + ms }); return id; },
        clearTimeout: id => timers.delete(id),
        setInterval: (fn, ms) => { const id = nextId++; timers.set(id, { fn, at: now + ms, every: ms }); return id; },
        clearInterval: id => timers.delete(id),
    };
    const advance = ms => {
        const end = now + ms;
        for (;;) {
            const due = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
            if (!due) break;
            const [id, t] = due;
            now = t.at;
            if (t.every) t.at += t.every; else timers.delete(id);
            t.fn();
        }
        now = end;
    };
    const context = vm.createContext({ document: { addEventListener() {} }, window: { addEventListener() {} }, performance: { now: () => 0 } });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/gestures.js`, 'utf8'), context);
    const recognizer = context.createGestureRecognizer(action => emitted.push(action), clock);
    return { recognizer, emitted, advance };
}

test('a swipe steps as soon as it crosses the threshold, before release', () => {
    const { recognizer: g, emitted, advance } = harness();
    g.down(1, 100, 100);
    g.move(1, 108, 100);
    assert.deepEqual(emitted, [], 'below the threshold nothing fires');
    g.move(1, 116, 102);
    assert.deepEqual(emitted, ['d'], 'fires on movement, not on pointerup');
    g.move(1, 140, 103);
    advance(100);
    g.up(1);
    assert.deepEqual(emitted, ['d'], 'one swipe is one step and never a tap');
});

test('holding after a swipe repeats, and sliding turns without lifting', () => {
    const { recognizer: g, emitted, advance } = harness();
    g.down(1, 0, 0);
    g.move(1, 0, -20);
    advance(219);
    assert.deepEqual(emitted, ['w']);
    advance(1 + 55 * 3);
    assert.deepEqual(emitted, ['w', 'w', 'w', 'w'], 'repeats every 55ms after 220ms');
    g.move(1, -16, -20);
    assert.equal(emitted.at(-1), 'a', 'turning fires immediately');
    const before = emitted.length;
    advance(219);
    assert.equal(emitted.length, before, 'a turn restarts the hold delay');
    g.up(1);
    advance(1000);
    assert.equal(emitted.length, before, 'lifting stops the run');
});

test('a quick tap is power, fired on release with no double-tap wait', () => {
    const { recognizer: g, emitted, advance } = harness();
    g.down(1, 50, 50);
    advance(80);
    g.up(1);
    assert.deepEqual(emitted, ['power']);
    g.down(2, 50, 50);
    advance(400);
    g.up(2);
    assert.deepEqual(emitted, ['power'], 'a long press is not a tap');
});

test('a two-finger swipe boosts and a two-finger tap does nothing', () => {
    const { recognizer: g, emitted, advance } = harness();
    g.down(1, 0, 0); g.down(2, 40, 0);
    g.move(2, 40, 30);
    assert.deepEqual(emitted, [], 'only the first finger steers');
    g.move(1, 0, 20);
    advance(220 + 55);
    assert.deepEqual(emitted, ['S', 'S']);
    g.up(2); g.up(1);
    g.down(3, 0, 0); g.down(4, 30, 0); g.up(4); g.up(3);
    assert.deepEqual(emitted, ['S', 'S']);
});

test('cancel stops a run without firing a tap', () => {
    const { recognizer: g, emitted, advance } = harness();
    g.down(1, 0, 0); g.move(1, 20, 0);
    g.cancel();
    advance(1000);
    g.up(1);
    assert.deepEqual(emitted, ['d']);
});
