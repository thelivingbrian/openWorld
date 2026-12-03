/* Shared, resolution-independent scenery for gameplay and the world editor.
 * Anchors are tile-centre / tile-bottom. Extents are in square world tiles;
 * collision lives in the source fragment, never in the painted silhouette. */
(function (root) {
    const catalog = {
        grave: { width: 1.05, height: 1.35 }, crypt: { width: 3.8, height: 3.65 },
        ironfence: { width: 1, height: 1.08 }, brazier: { width: 1.1, height: 1.5 },
        oak: { width: 2.8, height: 3.2 }, pine: { width: 2.4, height: 3.5 }, snowpine: { width: 2.4, height: 3.5 },
        birch: { width: 2.3, height: 3.1 }, cottage: { width: 5, height: 4 },
        lantern: { width: 1, height: 1.9 }, sign: { width: 1.5, height: 1.3 },
        rock: { width: 1.4, height: 1 }, flower: { width: 1, height: .75 },
        bench: { width: 2, height: 1.1 }, well: { width: 2.6, height: 1.8 },
        // Storefronts: the anchor tile is the door, where the service opens.
        shop: { width: 3, height: 2.6 }, office: { width: 3, height: 2.5 }, booth: { width: 2.6, height: 2.9 },
        kiosk: { width: 1, height: 1.6 }, board: { width: 2.6, height: 2.3 }, depot: { width: 5, height: 3.7 },
        hoist: { width: 2.4, height: 3.1 }, mast: { width: 1.8, height: 4 }, panel: { width: 1.4, height: 1.6 },
        crate: { width: 1, height: 1 }, support: { width: 1, height: 1.7 }, kelp: { width: 1, height: 1.9 },
        coral: { width: 1.2, height: 1 }, planter: { width: 1, height: 1.3 }, pillar: { width: 1, height: 2.5 },
    };
    function kind(classes) {
        const match = /(?:^|\s)scenery-([a-z]+)(?:\s|$)/.exec(classes || '');
        return match && catalog[match[1]] ? match[1] : null;
    }
    function draw(ctx, type, x, y, size, options = {}) {
        if (!catalog[type]) return;
        ctx.save(); ctx.translate(x, y); ctx.scale(size, size);
        ctx.globalAlpha = options.alpha ?? 1;
        const ellipse = (x, y, rx, ry, color) => {
            ctx.fillStyle = color; ctx.beginPath(); ctx.ellipse(x, y, rx, ry, 0, 0, Math.PI * 2); ctx.fill();
        };
        const box = (x, y, w, h, r, color) => {
            ctx.fillStyle = color; ctx.beginPath(); ctx.roundRect(x, y, w, h, r); ctx.fill();
        };
        const poly = (points, color) => {
            ctx.fillStyle = color; ctx.beginPath(); points.forEach(([x,y],i) => i ? ctx.lineTo(x,y) : ctx.moveTo(x,y)); ctx.closePath(); ctx.fill();
        };
        const shadow = (w, h = .2) => ellipse(.2, -.08, w, h, '#203f392b');
        if (type === 'grave') {
            shadow(.48, .2);
            box(-.46, -.29, .92, .24, .05, '#3e4749');
            box(-.32, -1.27, .64, 1.16, .22, '#7d8a87');
            box(-.26, -1.18, .47, .94, .16, '#9ba5a0');
            for (let i = 0; i < 2; i++) box(-.16, -.8 + i * .17, .31, .04, .02, '#5a6a67');
            ellipse(-.23, -.13, .15, .07, '#667f63');
        } else if (type === 'crypt') {
            shadow(1.8, .32);
            box(-1.65, -2.15, 3.3, 2, .1, '#626d72');
            poly([[-1.9,-2.15],[0,-3.6],[1.9,-2.15]], '#4b535e');
            poly([[-1.64,-2.15],[0,-3.37],[1.64,-2.15]], '#848e92');
            box(-.48, -1.9, .96, 1.75, .38, '#222933');
            for (const x of [-1.35, 1.12]) box(x, -2.14, .23, 1.9, .02, '#96a0a0');
            box(-.9, -.18, 1.8, .17, .03, '#a6afa9');
        } else if (type === 'ironfence') {
            box(-.5, -.67, 1, .075, .02, '#26343b');
            box(-.5, -.27, 1, .075, .02, '#26343b');
            for (const x of [-.35, 0, .35]) {
                box(x-.04, -.94, .08, .94, .02, '#344650');
                poly([[x-.09,-.87],[x,-1.07],[x+.09,-.87]], '#576b71');
            }
        } else if (type === 'brazier') {
            shadow(.5, .12);
            box(-.09, -.85, .18, .8, .03, '#5b6b6f');
            poly([[-.49,-.96],[-.3,-.65],[.3,-.65],[.49,-.96]], '#3d4c58');
            ellipse(0, -.98, .48, .15, '#7a9391');
            poly([[-.26,-.99],[-.32,-1.27],[-.12,-1.18],[.05,-1.48],[.22,-1.14],[.34,-1.25],[.26,-.99]], '#81ddad');
            ellipse(0, -1.05, .18, .11, '#d4f3b2');
        } else if (type === 'oak' || type === 'birch') {
            shadow(1.1, .28);
            const birch = type === 'birch';
            box(-.18, -1.55, .36, 1.5, .09, birch ? '#e7dcc0' : '#805c43');
            box(-.12, -1.5, .1, 1.4, .04, birch ? '#fff0cf' : '#b18a5e');
            if (birch) for(let i=0;i<3;i++) box(-.16,-.35-i*.33,.2,.055,.02,'#7c7966');
            poly([[-.06,-.65],[-.55,-1.45],[-.4,-1.5],[.1,-.9]], birch ? '#c4c2a2' : '#805c43');
            const dark = birch ? '#578a64' : '#326c57';
            const mid = birch ? '#83ae76' : '#4c9269';
            const light = birch ? '#b6ce88' : '#7fb074';
            ellipse(0,-1.9,birch?.95:1.28,.94,dark);
            ellipse(-.65,-1.85,.65,.65,dark); ellipse(.6,-1.8,.7,.64,dark);
            ellipse(-.25,-2.42,.83,.76,mid); ellipse(.48,-2.25,.68,.65,mid);
            ellipse(-.6,-2.12,.63,.64,mid); ellipse(.13,-1.96,.7,.64,mid);
            ellipse(-.33,-2.65,.55,.39,light); ellipse(-.77,-2.2,.28,.22,light);
            ellipse(.53,-2.4,.18,.13,'#b2ca8b');
            box(-.55,-1.64,.35,.08,.04,'#25544538');
        } else if (type === 'pine' || type === 'snowpine') {
            shadow(.95,.24); box(-.15,-1.1,.3,1.05,.06,'#8d7556');
            for (let i=0;i<3;i++) {
                const yy=-.65-i*.8, w=1.13-i*.25;
                ctx.fillStyle=i===0?'#286653':i===1?'#367c60':'#559575';
                ctx.beginPath(); ctx.moveTo(0,yy-1.25); ctx.quadraticCurveTo(w*.5,yy-.55,w,yy-.12);
                ctx.quadraticCurveTo(w*1.1,yy+.2,0,yy+.22); ctx.quadraticCurveTo(-w*1.1,yy+.2,-w,yy-.12);
                ctx.quadraticCurveTo(-w*.45,yy-.55,0,yy-1.25); ctx.fill();
                poly([[0,yy-1.22],[-w*.75,yy-.1],[-w*.25,yy-.28]],'#a8cba038');
                if (type==='snowpine') {ctx.fillStyle='#dfebdd';ctx.beginPath();ctx.moveTo(0,yy-1.22);ctx.quadraticCurveTo(w*.25,yy-.82,w*.48,yy-.57);ctx.quadraticCurveTo(w*.12,yy-.46,0,yy-.62);ctx.quadraticCurveTo(-w*.28,yy-.41,-w*.53,yy-.52);ctx.quadraticCurveTo(-w*.25,yy-.85,0,yy-1.22);ctx.fill();}
            }
        } else if (type === 'cottage') {
            shadow(2.5,.35);
            box(-2.12,-1.96,4.24,1.9,.1,'#e4d8ac');
            box(1.58,-1.96,.54,1.9,.05,'#c5b98f');
            box(-2.15,-.25,4.3,.2,.04,'#a6a58a');
            box(-1.8,-3.6,.55,1.1,.06,'#bd8267'); box(-1.89,-3.64,.72,.18,.04,'#e7b396');
            poly([[-2.5,-1.8],[-1.55,-3.55],[1.43,-3.55],[2.5,-1.8]],'#914e4b');
            poly([[-2.47,-1.9],[-1.54,-3.55],[1.35,-3.55],[2.22,-1.9]],'#cb7967');
            poly([[-2.42,-1.92],[-1.5,-3.5],[-1.26,-3.5],[-2.13,-1.92]],'#e4a080');
            for(let i=0;i<3;i++) box(-1.8-i*.19,-3.12+i*.43,3.58+i*.38,.045,.02,'#a45e534d');
            box(-2.47,-1.94,4.95,.16,.07,'#854c48');
            box(-.49,-1.45,.98,1.45,.12,'#967351'); box(-.34,-1.32,.68,1.27,.08,'#557c6d');
            box(-.22,-1.18,.44,.42,.06,'#a7d6cb'); ellipse(.21,-.57,.055,.055,'#f4ce79');
            box(-.62,-.08,1.24,.18,.05,'#c1bba0');
            for (const xx of [-1.38,1.31]) {
                box(xx-.34,-1.45,.68,.73,.12,'#f7e9c4'); box(xx-.25,-1.36,.5,.53,.07,'#7eaaa4');
                box(xx-.025,-1.38,.05,.57,0,'#e5dcc0'); box(xx-.27,-1.12,.54,.05,0,'#e5dcc0');
                box(xx-.42,-.72,.84,.14,.03,'#ae7f5d');
                for(let j=0;j<4;j++) ellipse(xx-.27+j*.18,-.75,.1,.13,j%2?'#eeb99b':'#5c8c61');
            }
        } else if (type === 'well') {
            shadow(1.3,.36);
            box(-1.15,-.9,2.3,.75,.15,'#8f9d88');
            ellipse(0,-.3,1.15,.35,'#8f9d88');
            for(let i=0;i<6;i++) box(-.95+i*.37,-.65,.025,.4,.01,'#6c81713a');
            ellipse(0,-.96,1.2,.62,'#d0cfb1');
            ellipse(0,-1, .91,.4,'#4e939c');
            ellipse(-.1,-1.07,.67,.22,'#83b6b2');
            box(-.16,-1.57,.32,.62,.08,'#b4bda3');
            ellipse(0,-1.57,.27,.14,'#e3dcc0');
            ellipse(0,-1.62,.14,.07,'#a6d0c4');
        } else if (type === 'lantern') {
            shadow(.4,.12); box(-.06,-1.55,.12,1.5,.04,'#5d6d5c');
            box(-.25,-1.65,.5,.55,.09,'#65735d'); box(-.16,-1.55,.32,.34,.06,'#ffe4a1');
            poly([[-.33,-1.65],[0,-1.88],[.33,-1.65]],'#4d6559');
            ellipse(0,-1.38,.38,.4,'#ffe4a118');
        } else if (type === 'sign') {
            shadow(.5,.15); box(-.07,-.8,.14,.78,.04,'#8c7956');
            box(-.65,-1.22,1.3,.58,.1,'#846b4e'); box(-.59,-1.17,1.18,.43,.07,'#d5bd87');
            box(-.4,-1.03,.7,.055,.025,'#7d7f5f'); box(-.4,-.9,.45,.045,.02,'#7d7f5f');
        } else if (type === 'rock') {
            shadow(.64,.18); ellipse(0,-.34,.65,.38,'#7f9485'); ellipse(-.12,-.47,.49,.35,'#aab9a1');
            ellipse(-.2,-.63,.25,.12,'#c5d0b5');
        } else if (type === 'bench') {
            shadow(.9,.19); box(-.7,-.5,.12,.47,.03,'#667a63'); box(.58,-.5,.12,.47,.03,'#667a63');
            box(-.87,-1,1.74,.32,.06,'#be9262'); box(-.9,-.55,1.8,.23,.05,'#d0ac76');
            box(-.9,-.34,1.8,.08,.02,'#9c7c55');
        } else if (type === 'flower') {
            for (let i=0;i<3;i++) {
                const xx=(i-1)*.25, yy=-.25-(i%2)*.2;
                box(xx-.025,yy,.05,-yy,.02,'#5e8e65');
                ellipse(xx,yy,.12,.1,i%2?'#f0c985':'#f2dac1'); ellipse(xx,yy,.04,.04,'#cc9c59');
            }
        } else drawWork(type, { box, ellipse, poly, shadow, ctx });
        ctx.restore();
    }
    // Service buildings and regional fixtures. Small, rounded and readable:
    // storefronts read as places you walk into, not teleport pads.
    function drawWork(type, { box, ellipse, poly, shadow, ctx }) {
        const door = (w, h, color) => { box(-w/2,-h,w,h,.12,'#5a4636'); box(-w/2+.06,-h+.06,w-.12,h-.06,.09,color); ellipse(w/2-.16,-h/2,.04,.04,'#f4ce79'); };
        const windowBox = (x, y, w, h) => { box(x,y,w,h,.08,'#f7e9c4'); box(x+.06,y+.06,w-.12,h-.12,.05,'#7eaaa4'); };
        if (type === 'shop') {
            shadow(1.5,.25); box(-1.35,-1.95,2.7,1.9,.1,'#eadfbf'); box(-1.35,-.22,2.7,.18,.04,'#b9a988');
            windowBox(-1.15,-1.45,.7,.62); windowBox(.45,-1.45,.7,.62);
            for (let i=0;i<3;i++) ellipse(-.95+i*.17,-.95,.07,.06,['#c98b5a','#9b7fd1','#8fb0a4'][i]);
            door(.58,1.25,'#5f8f7f');
            for (let i=0;i<6;i++) { box(-1.5+i*.5,-2.25,.5,.42,.04,i%2?'#f3ead2':'#e8a85a'); ellipse(-1.25+i*.5,-1.83,.25,.09,i%2?'#f3ead2':'#e8a85a'); }
        } else if (type === 'office') {
            shadow(1.5,.25); box(-1.3,-1.9,2.6,1.85,.08,'#d6dccf'); box(-1.42,-2.12,2.84,.26,.07,'#6b7f73');
            box(-.5,-2.48,1,.38,.08,'#2f3b45'); ctx.strokeStyle='#9fd0e8'; ctx.lineWidth=.06; ctx.beginPath(); ctx.arc(0,-2.29,.11,.4,Math.PI*1.75); ctx.stroke();
            windowBox(-1.1,-1.5,.62,.6); windowBox(.48,-1.5,.62,.6); door(.6,1.25,'#6b8fb0');
            box(-1.3,-.2,2.6,.16,.04,'#a8b0a4');
        } else if (type === 'booth') {
            shadow(1.2,.24); box(-1.05,-2.55,2.1,2.5,.32,'#4f6475'); box(-1.05,-2.85,2.1,.42,.18,'#5b8fd6');
            box(-.7,-2.74,1.4,.18,.08,'#e8f3fb'); box(-.82,-2.1,1.64,.62,.14,'#a9d7ec'); box(-.7,-2,.8,.42,.08,'#d9f0f8');
            box(-1.05,-1.35,2.1,.12,.04,'#9fd0e8'); door(.62,1.18,'#2f3b45');
        } else if (type === 'kiosk') {
            shadow(.42,.13); box(-.32,-1.5,.64,1.45,.14,'#4f6475'); box(-.24,-1.38,.48,.42,.07,'#a9d7ec');
            box(-.18,-.82,.36,.08,.03,'#e0a84a'); box(-.12,-.62,.24,.18,.03,'#2f3b45');
        } else if (type === 'board') {
            shadow(1.2,.2); for (const x of [-.95,.85]) box(x,-1.3,.1,1.28,.04,'#4a5560');
            box(-1.25,-2.25,2.5,1.1,.12,'#2f3b45'); box(-1.15,-2.15,2.3,.9,.08,'#17222b');
            [['#e8a85a',.8],['#7fe3d6',.55],['#f3ead2',.95],['#9fd0e8',.4]].forEach(([c,w],i)=>box(-1.02,-2.05+i*.2,2.04*w,.1,.04,c));
        } else if (type === 'depot') {
            shadow(2.4,.34); box(-2.3,-2.6,4.6,2.55,.14,'#8d989c'); box(-2.45,-2.95,4.9,.45,.12,'#56626d');
            for (let i=0;i<9;i++) box(-2.3+i*.52,-2.9,.05,.36,.02,'#3f4950');
            box(-.75,-3.65,1.5,.78,.16,'#2f3b45'); ctx.strokeStyle='#9fd0e8'; ctx.lineWidth=.1; ctx.beginPath(); ctx.ellipse(0,-3.26,.38,.24,0,0,Math.PI*2); ctx.stroke();
            ellipse(0,-3.26,.13,.08,'#e8f3fb'); windowBox(-2,-2.05,.9,.62); windowBox(1.1,-2.05,.9,.62);
            box(-.8,-1.7,1.6,1.68,.12,'#3b444d'); box(-.68,-1.58,1.36,1.56,.08,'#9fd0e8'); box(-2.3,-.2,4.6,.16,.04,'#6c7478');
            for (const x of [-1.55,1.55]) ellipse(x,-2.35,.09,.09,'#e8a85a');
        } else if (type === 'hoist') {
            shadow(1.2,.22); poly([[-1,0],[-.12,-2.8],[.12,-2.8],[1,0],[.8,0],[0,-2.4],[-.8,0]],'#8f6b47');
            box(-.9,-1.2,1.8,.12,.04,'#6f5236'); ellipse(0,-2.75,.42,.42,'#56626d'); ellipse(0,-2.75,.28,.28,'#c9ccc5');
            box(-.02,-2.75,.04,2.1,.01,'#3b3b3b'); box(-.22,-.65,.44,.36,.06,'#c98b5a'); ellipse(.55,-1.55,.12,.12,'#e8a85a');
        } else if (type === 'mast') {
            shadow(.8,.2); for (const s of [-1,1]) poly([[s*.55,0],[s*.08,-3.6],[s*.16,-3.6],[s*.7,0]],'#6b6f73');
            for (let i=0;i<5;i++) { const y=-.5-i*.68, w=.55-i*.09; box(-w,y,2*w,.06,.02,'#8b9094'); }
            ellipse(.35,-3.45,.42,.28,'#c9ccc5'); ellipse(.35,-3.45,.3,.18,'#a7aca8'); ellipse(0,-3.85,.1,.1,'#d9b45a');
        } else if (type === 'panel') {
            shadow(.7,.16); box(-.6,-1.45,1.2,1.4,.12,'#3d5566'); box(-.5,-1.35,1,.55,.08,'#17222b');
            ctx.strokeStyle='#7fe3d6'; ctx.lineWidth=.05; ctx.beginPath(); ctx.arc(0,-1.05,.22,Math.PI,Math.PI*1.8); ctx.stroke();
            for (const x of [-.3,0,.3]) ellipse(x,-.55,.1,.1,x? '#58c4f0':'#e8a85a');
        } else if (type === 'crate') {
            shadow(.5,.14); box(-.42,-.85,.84,.82,.08,'#a8794d'); box(-.42,-.85,.84,.12,.04,'#c49563');
            box(-.36,-.5,.72,.05,.02,'#7c5636'); box(-.03,-.78,.06,.72,.02,'#7c5636');
        } else if (type === 'support') {
            for (const x of [-.4,.3]) box(x,-1.55,.1,1.52,.03,'#7c5636'); box(-.48,-1.65,.96,.16,.05,'#946a43');
        } else if (type === 'kelp') {
            ctx.lineCap='round'; [['#3f8f6a',-.22],['#5fb07f',.05],['#2f7a5c',.25]].forEach(([c,x],i)=>{ ctx.strokeStyle=c; ctx.lineWidth=.12; ctx.beginPath(); ctx.moveTo(x,0); ctx.bezierCurveTo(x+.25,-.5,x-.25,-1.1,x+.12,-1.65+i*.15); ctx.stroke(); });
        } else if (type === 'coral') {
            ellipse(0,-.12,.5,.14,'#0d243633'); ctx.lineCap='round'; ctx.lineWidth=.13;
            [['#f08a7a',[[-.1,0],[-.3,-.5],[-.45,-.75]]],['#f3b07a',[[0,0],[.1,-.55],[.35,-.8]]],['#e86f8f',[[.05,0],[.3,-.35],[.5,-.45]]]].forEach(([c,pts])=>{ ctx.strokeStyle=c; ctx.beginPath(); pts.forEach(([x,y],i)=>i?ctx.lineTo(x,y):ctx.moveTo(x,y)); ctx.stroke(); });
        } else if (type === 'planter') {
            shadow(.42,.12); box(-.32,-.5,.64,.48,.1,'#b9a07f'); ellipse(0,-.78,.42,.36,'#4c9269'); ellipse(-.12,-.9,.22,.18,'#7fb074');
        } else if (type === 'pillar') {
            shadow(.45,.12); box(-.28,-2.2,.56,2.15,.06,'#c9c3b3'); box(-.4,-2.45,.8,.28,.06,'#e3ddcc'); box(-.4,-.2,.8,.18,.05,'#b3ac9b');
        }
    }
    root.BloopScenery = { catalog, kind, draw };
    if (typeof module !== 'undefined') module.exports = root.BloopScenery;
})(typeof globalThis !== 'undefined' ? globalThis : window);
