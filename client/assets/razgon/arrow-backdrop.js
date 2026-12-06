/* мягкий 3D-фон только вокруг логотипа: сетка-волна, редкие кольца и пыль; края растворяются маской */
(function(){
if(!window.THREE)return;
let reduced = false, visible = true, state = 'off', request = 0, last = 0;
const S={off:{amp:.15,wsp:.12,ssp:.08,slen:.2,gi:.10,si:.16,rsp:.02,ra:.05,or:0,gr:0,glow:.10},
 connecting:{amp:.5,wsp:.55,ssp:1.1,slen:1.5,gi:.28,si:.4,rsp:.3,ra:.28,or:1,gr:0,glow:.33},
 on:{amp:.3,wsp:.28,ssp:.45,slen:.7,gi:.2,si:.28,rsp:.1,ra:.18,or:.1,gr:1,glow:.3}};
const COL='uniform float uOr,uGr;vec3 colA(){return mix(mix(vec3(.55,.58,.64),vec3(1.,.33,.07),uOr),vec3(.2,1.,.65),uGr);}vec3 colB(){return mix(mix(vec3(.30,.34,.42),vec3(1.,.70,.2),uOr),vec3(.15,.6,1.),uGr);}';
const ADD={blending:THREE.CustomBlending,blendEquation:THREE.AddEquation,blendSrc:THREE.SrcAlphaFactor,blendDst:THREE.OneFactor,blendSrcAlpha:THREE.ZeroFactor,blendDstAlpha:THREE.OneFactor};
function make(box){
 let R;try{R=new THREE.WebGLRenderer({alpha:true,antialias:false,powerPreference:'low-power'})}catch(e){return null}
 R.setPixelRatio(1);R.setClearColor(0,0);box.appendChild(R.domElement);
 const scene=new THREE.Scene(),cam=new THREE.PerspectiveCamera(55,1,.1,200);cam.position.set(0,0,9);cam.lookAt(0,-.6,-10);
 const U={uT:{value:0},uAmp:{value:0},uWs:{value:0},uGi:{value:0},uOr:{value:0},uGr:{value:0},uPulse:{value:9},uSsp:{value:0},uSlen:{value:0},uSi:{value:0},uGlow:{value:0}};
 const g=new THREE.Mesh(new THREE.PlaneGeometry(2,2),new THREE.ShaderMaterial({uniforms:U,depthTest:false,depthWrite:false,transparent:true,...ADD,
  vertexShader:'varying vec2 v;void main(){v=uv;gl_Position=vec4(position.xy,.999,1.);}',
  fragmentShader:'varying vec2 v;uniform float uGlow;'+COL+'void main(){vec2 p=v-.5;float r=length(p);gl_FragColor=vec4(colA()*uGlow*exp(-r*r*7.)*.5,1.);}'}));
 g.frustumCulled=false;g.renderOrder=-10;scene.add(g);
 const floor=new THREE.Mesh(new THREE.PlaneGeometry(90,60,75,50),new THREE.ShaderMaterial({uniforms:U,transparent:true,depthWrite:false,side:THREE.DoubleSide,extensions:{derivatives:true},...ADD,
  vertexShader:'uniform float uT,uAmp,uWs;varying vec2 vUv;varying float vD,vH;void main(){vUv=uv;vec3 p=position;float h=sin(p.x*.35+uT*uWs)*.55+sin(p.y*.45-uT*uWs*1.3)*.45+sin((p.x+p.y)*.2+uT*uWs*.7)*.5;p.z+=h*uAmp;vH=h;vec4 mv=modelViewMatrix*vec4(p,1.);vD=-mv.z;gl_Position=projectionMatrix*mv;}',
  fragmentShader:'uniform float uGi,uPulse;varying vec2 vUv;varying float vD,vH;'+COL+'void main(){vec2 q=vUv*vec2(90.,60.);vec2 f=abs(fract(q-.5)-.5)/fwidth(q);float l=1.-min(min(f.x,f.y),1.);float fade=smoothstep(60.,10.,vD)*smoothstep(1.,6.,vD);vec3 c=mix(colA(),colB(),clamp(vD/45.,0.,1.));float d=vD-uPulse*25.;float ring=exp(-d*d*.02)*step(uPulse,2.);float a=(l*.8+.05*(vH*.5+.5))*uGi*fade;gl_FragColor=vec4(c*(a+ring*.3*fade),1.);}'}));
 floor.rotation.x=-Math.PI/2;floor.position.set(0,-4.5,-20);floor.frustumCulled=false;scene.add(floor);
 const NR=6,DZ=60,rings=[];
 for(let i=0;i<NR;i++){const m=new THREE.Mesh(new THREE.RingGeometry(6.9,7,96),new THREE.MeshBasicMaterial({transparent:true,opacity:0,depthWrite:false,side:THREE.DoubleSide,...ADD}));m.frustumCulled=false;scene.add(m);rings.push(m)}
 const NS=140,pos=new Float32Array(NS*6),sd=new Float32Array(NS*6);
 for(let i=0;i<NS;i++){const a=Math.random()*6.283,r=3+Math.sqrt(Math.random())*12,x=Math.cos(a)*r,y=Math.sin(a)*r*.7,sp=.5+Math.random(),ph=Math.random();
  for(let k=0;k<2;k++){const j=i*6+k*3;pos[j]=x;pos[j+1]=y;sd[j]=sp;sd[j+1]=ph;sd[j+2]=k}}
 const sg=new THREE.BufferGeometry();sg.setAttribute('position',new THREE.BufferAttribute(pos,3));sg.setAttribute('aS',new THREE.BufferAttribute(sd,3));
 const st=new THREE.LineSegments(sg,new THREE.ShaderMaterial({uniforms:U,transparent:true,depthWrite:false,...ADD,
  vertexShader:'attribute vec3 aS;uniform float uT,uSsp,uSlen;varying float vA;void main(){float zh=-50.+mod(aS.y*60.+uT*uSsp*aS.x*4.,60.);vec3 p=vec3(position.xy,zh-aS.z*uSlen*aS.x);vA=smoothstep(-50.,-35.,zh)*(1.-smoothstep(4.,9.,zh))*(1.-aS.z*.85);gl_Position=projectionMatrix*modelViewMatrix*vec4(p,1.);}',
  fragmentShader:'varying float vA;uniform float uSi;'+COL+'void main(){gl_FragColor=vec4(mix(colA(),vec3(1.),.2)*vA*uSi,1.);}'}));
 st.frustumCulled=false;scene.add(st);
 const o={U,R,rings,cur:Object.assign({},S.off),vis:true};
 function rs(){const w=box.clientWidth,h=box.clientHeight;if(w&&h){R.setSize(w,h,false);cam.aspect=w/h;cam.updateProjectionMatrix()}}
 new ResizeObserver(()=>{rs();o.render?.()}).observe(box);rs();
 o.render=()=>{if(o.vis)R.render(scene,cam)};
 return o;
}
const layer=make(document.getElementById('backdrop'));
if(!layer)return;
const L=[layer];
const cur=Object.assign({},S.off);let T=0,prev='off';
function frame(now){
 request=0;
 const moving=visible&&!document.hidden&&!reduced;
 const dt=moving&&last ? Math.min((now-last)/1000,.05) : 0;
 last=now;T+=dt;
 const st=state;if(!reduced&&st==='on'&&prev!=='on')L.forEach(x=>x.U.uPulse.value=0);prev=st;
 const k=moving ? 1-Math.exp(-dt*1.4) : 1,tg=S[st];for(const q in tg)cur[q]+=(tg[q]-cur[q])*k;
 L.forEach(x=>{const U=x.U;
  U.uT.value=T;U.uAmp.value=cur.amp;U.uWs.value=cur.wsp;U.uGi.value=cur.gi;U.uSi.value=cur.si;U.uSsp.value=cur.ssp;U.uSlen.value=cur.slen;U.uOr.value=cur.or;U.uGr.value=cur.gr;U.uGlow.value=cur.glow;
  if(U.uPulse.value<9)U.uPulse.value+=dt*.8;
  x.rings.forEach((m,i)=>{const z=6-((i*60/6+T*cur.rsp*8)%60);m.position.z=z;const f=Math.min(1,(z+54)/14)*(1-Math.max(0,(z-1)/5));m.material.opacity=Math.max(0,f)*cur.ra;m.material.color.setRGB(.55+cur.or*.45-cur.gr*.35,.58-cur.or*.25+cur.gr*.42,.64-cur.or*.55+cur.gr*.01)});
  x.render()});
 if(moving)request=requestAnimationFrame(frame);
}
function refresh(){cancelAnimationFrame(request);last=0;frame(performance.now());}
window.setArrowBackdrop=(next,reduce,active)=>{
 state=next;reduced=reduce;visible=active;
 if(reduced){T=0;layer.U.uPulse.value=9}
 refresh();
};
document.addEventListener('visibilitychange',refresh);
refresh();
})();
