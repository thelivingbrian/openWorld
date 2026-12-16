const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

test('world palettes drive static and animated canvas colors and reset between worlds', () => {
    const context = vm.createContext({
        window: { addEventListener() {} },
        document: { getElementById() { return null; } },
    });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`, 'utf8'), context);
    vm.runInContext(`applyCanvasPalette({ cssRules: [
        { selectorText: '.custom', style: { backgroundColor: 'rgba(80, 120, 160, 0.5)' } },
        { selectorText: '.green', style: { backgroundColor: 'rgb(12, 34, 56)' } },
        { selectorText: '.green-b', style: { borderColor: 'rgb(0, 0, 0)' } }
    ] });`, context);
    assert.equal(vm.runInContext('COLOR_MAP.custom', context), 'rgba(80, 120, 160, 0.5)');
    assert.equal(vm.runInContext('COLOR_MAP.green', context), 'rgb(12, 34, 56)');
    assert.equal(vm.runInContext('mixColor(COLOR_MAP.custom, COLOR_MAP.green, 0.5)', context), 'rgba(46, 77, 108, 0.75)');
    vm.runInContext('applyCanvasPalette({ cssRules: [] })', context);
    assert.equal(vm.runInContext('COLOR_MAP.custom', context), undefined);
    assert.equal(vm.runInContext('COLOR_MAP.green', context), 'rgb(32, 255, 60)');
});

test('stage redraw paints authored ground without tinting the screen backdrop', () => {
    const fills = [];
    const canvas = { width: 60, height: 30 };
    const ground = {
        canvas, clearRect() {}, save() {}, restore() {}, beginPath() {}, roundRect() {},
        fill() { fills.push(this.fillStyle); },
    };
    canvas.getContext = () => ground;
    const screen = { style: {} };
    const context = vm.createContext({
        window: { addEventListener() {} },
        document: { getElementById: id => ({ screen, Lg1: canvas })[id] ?? null },
        requestAnimationFrame() {},
        performance: { now: () => 0 },
        topLeftY: 0, topLeftX: 0, height: 1, width: 2,
    });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`, 'utf8'), context);
    vm.runInContext("stage.Lg1[0][0] = 'dark-grass'; redrawStage()", context);
    assert.deepEqual(fills, ['rgb(160, 200, 130)']);
    assert.equal(screen.style.backgroundColor, undefined);
    vm.runInContext('resetStageBuffers(); redrawStage()', context);
    assert.equal(fills.length, 1);
    assert.equal(screen.style.backgroundColor, undefined);
});

test('scenery uses anchored depth ordering and keeps offscreen canopy anchors', () => {
    const context = vm.createContext({window:{addEventListener(){}},document:{getElementById(){return null;}},
        topLeftY:10,topLeftX:10,height:12,width:24,stageHeight:48,stageWidth:48});
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/scenery.js`,'utf8'),context);
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`,'utf8'),context);
    vm.runInContext(`stage.Lf2[24][15]='scenery-pine'; stage.Lf2[14][15]='scenery-oak'; stage.Lp1[13][15]='sky-blue'; stage.Lp1[15][15]='fuchsia';`,context);
    const items=JSON.parse(vm.runInContext(`JSON.stringify([...worldDrawables().objects,...worldDrawables().players].sort((a,b)=>a.order-b.order))`,context));
    assert.deepEqual(items.map(x=>x.kind||x.classes),['sky-blue','oak','fuchsia','pine']);
    assert.equal(vm.runInContext(`BloopScenery.kind('scenery-unknown')`,context),null);
    vm.runInContext('resetStageBuffers()',context);
    assert.equal(vm.runInContext('worldDrawables().objects.length + worldDrawables().players.length',context),0);
});

test('responsive camera dimensions stay bounded and use short landscape screens', () => {
    const context=vm.createContext({window:{addEventListener(){}},document:{addEventListener(){}}});
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/game-shell.js`,'utf8'),context);
    const viewport=(w,h)=>JSON.parse(vm.runInContext(`JSON.stringify(desiredViewport(${w},${h}))`,context));
    assert.deepEqual(viewport(667,300),{rows:11,columns:24});
    assert.deepEqual(viewport(375,667),{rows:22,columns:12});
    assert.deepEqual(viewport(8000,8000),{rows:32,columns:32});
    assert.deepEqual(viewport(10,10),{rows:8,columns:8});
});

test('fullscreen failures leave a usable fallback and an accurate button state', async () => {
    const button={setAttribute(name,value){this[name]=value;}},notice={textContent:'',hidden:true},timers=[];
    const document={documentElement:{requestFullscreen:async()=>{throw Error('denied');}},fullscreenElement:null,fullscreenEnabled:true,addEventListener(){},querySelector(){return null;},getElementById(id){return id==='fullscreen-toggle'?button:notice;}};
    const context=vm.createContext({window:{addEventListener(){}},document,setTimeout:fn=>timers.push(fn),clearTimeout(){}});
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/game-shell.js`,'utf8'),context);
    await vm.runInContext('toggleGameFullscreen()',context);
    assert.match(notice.textContent,/could not open/);
    assert.equal(notice.hidden,false);
    timers.forEach(fn=>fn());
    assert.equal(notice.hidden,true,'notices dismiss themselves');
    vm.runInContext('updateFullscreenControl()',context);
    assert.equal(button['aria-pressed'],'false');
    assert.equal(button['aria-label'],'Enter fullscreen');
    assert.equal(button.hidden,false);
    document.fullscreenEnabled=false;
    vm.runInContext('updateFullscreenControl()',context);
    assert.equal(button.hidden,true,'iPhone Safari hides the control it cannot honor');
});

test('classic shell keeps the original square board at CSS resolution', () => {
    const canvases={}, game={style:{}};
    for (const id of ['Lg1','Lp1']) canvases[id]={style:{},getContext(){return {canvas:canvases[id],setTransform(...a){canvases[id].transform=a;}};}};
    const page={dataset:{shell:'classic'}};
    const context=vm.createContext({
        window:{addEventListener(){},innerWidth:1000,innerHeight:600,devicePixelRatio:3,matchMedia:()=>({matches:false})},
        document:{getElementById:id=>({page,game,screen:{getBoundingClientRect:()=>({width:1000,height:600})}})[id]??canvases[id]??null},
        requestAnimationFrame(){},topLeftY:0,topLeftX:0,height:16,width:16,stageHeight:64,stageWidth:64,
    });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`,'utf8'),context);
    vm.runInContext('resizeCanvas()',context);
    assert.equal(game.style.width,'400px','40% of a landscape screen, 16 tiles of 25px');
    assert.equal(canvases.Lg1.width,400);
    page.dataset.shell='responsive';
    vm.runInContext('resizeCanvas()',context);
    assert.equal(canvases.Lg1.width,2*vm.runInContext('cellSize*16',context),'fine pointers render at up to 2x');
    context.window.matchMedia=()=>({matches:true});
    vm.runInContext('resizeCanvas()',context);
    assert.equal(canvases.Lg1.width,vm.runInContext('cellSize*16',context),'touch devices render at 1x');
});

test('single tile swaps repaint one cell instead of the whole stage', () => {
    const cleared=[], frames=[];
    const ctx={canvas:{width:480,height:480},clearRect:(...a)=>cleared.push(a),save(){},restore(){},beginPath(){},fill(){},roundRect(){},stroke(){},setTransform(){}};
    const canvas={getContext:()=>ctx,style:{}};
    const context=vm.createContext({
        window:{addEventListener(){}},performance:{now:()=>0},requestAnimationFrame:fn=>frames.push(fn),topLeftY:0,topLeftX:0,height:16,width:16,
        document:{getElementById:id=>id.startsWith('L')?canvas:null},
    });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`,'utf8'),context);
    vm.runInContext("stage.Lg1[2][3]='dark-grass'; drawStageCell('Lg1',2,3,'')",context);
    assert.equal(cleared.length,1,'only the changed cell is cleared');
    assert.equal(frames.length,0,'no full redraw is scheduled');
    vm.runInContext("stage.Lp1[2][3]='sky-blue'; drawStageCell('Lp1',2,3,''); drawStageCell('Lp1',2,4,'')",context);
    assert.equal(frames.length,1,'character changes share one object-layer frame');
    vm.runInContext("scheduleStageDraw(); drawStageCell('Lg1',2,3,'')",context);
    assert.equal(cleared.length,1,'cells wait for a pending full redraw');
});

test('only the viewer triggers fading, which reveals everyone beneath the same scenery', () => {
    const draws=[];
    const makeContext=name=>new Proxy({name,canvas:{width:640,height:480}}, {
        get(target,key) {return key in target ? target[key] : ()=>{};},
    });
    const main=makeContext('main');
    const canvas={getContext:()=>main}; main.canvas=canvas;
    const context=vm.createContext({
        window:{addEventListener(){}},performance:{now:()=>0},topLeftY:10,topLeftX:10,height:12,width:24,stageHeight:48,stageWidth:48,
        document:{getElementById:id=>id==='Lp1'?canvas:null},
        BloopScenery:{catalog:{oak:{width:2.8,height:3.2}},kind:classes=>classes==='scenery-oak'?'oak':null,
            draw:(ctx,kind,x,y,size,options)=>draws.push({context:ctx.name,x,alpha:options?.alpha??1,operation:ctx.globalCompositeOperation})},
    });
    vm.runInContext(fs.readFileSync(`${__dirname}/assets/canvas.js`,'utf8'),context);
    vm.runInContext(`stage.Lf2[14][15]='scenery-oak';stage.Lf2[14][20]='scenery-oak';
        stage.Lp1[13][15]='sky-blue';stage.Lp1[13][16]='sky-blue';stage.Lp1[13][20]='orange';drawWorldObjects()`,context);
    assert.deepEqual(draws.filter(x=>x.context==='main').map(x=>x.alpha),[1,1]);
    draws.length=0;
    vm.runInContext('localPlayerPosition={y:13,x:15};drawWorldObjects()',context);
    assert.deepEqual(draws.filter(x=>x.context==='main').map(x=>x.alpha),[.48,1]);
    assert.equal(draws.length,2, 'only scenery is drawn; no per-character occlusion masks');
    draws.length=0;
    vm.runInContext('localPlayerPosition={y:15,x:15};drawWorldObjects()',context);
    assert.deepEqual(draws.filter(x=>x.context==='main').map(x=>x.alpha),[1,1]);
    vm.runInContext('resetStageBuffers()',context);
    assert.equal(vm.runInContext('localPlayerPosition',context),null);
});
