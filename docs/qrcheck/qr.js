function qrMake(text){
const data=[...new TextEncoder().encode(text)];
const CAP=[0,17,32,53,78,106,134,154,192,230,271],TOT=[0,26,44,70,100,134,172,196,242,292,346],ECB=[0,7,10,15,20,26,18,20,24,30,18],NB=[0,1,1,1,1,1,2,2,2,2,4];
const ALIGN=[[],[],[6,18],[6,22],[6,26],[6,30],[6,34],[6,22,38],[6,24,42],[6,26,46],[6,28,50]];
let v=1;while(v<=10&&data.length>CAP[v])v++;if(v>10)return null;
const total=TOT[v],ec=ECB[v],nb=NB[v],dataCw=total-ec*nb;
const bits=[];const put=(x,n)=>{for(let i=n-1;i>=0;i--)bits.push((x>>i)&1)};
put(4,4);put(data.length,v<=9?8:16);data.forEach(b=>put(b,8));
const cap=dataCw*8;for(let i=0;i<4&&bits.length<cap;i++)bits.push(0);while(bits.length%8)bits.push(0);
const cw=[];for(let i=0;i<bits.length;i+=8){let x=0;for(let j=0;j<8;j++)x=x*2+bits[i+j];cw.push(x)}
for(let p=0;cw.length<dataCw;p++)cw.push(p%2?0x11:0xEC);
const EXP=new Array(512),LOG=new Array(256);{let x=1;for(let i=0;i<255;i++){EXP[i]=x;LOG[x]=i;x<<=1;if(x&256)x^=0x11D}for(let i=255;i<512;i++)EXP[i]=EXP[i-255]}
const mul=(a,b)=>a&&b?EXP[LOG[a]+LOG[b]]:0;
let g=[1];for(let i=0;i<ec;i++){const n=new Array(g.length+1).fill(0);for(let j=0;j<g.length;j++){n[j]^=g[j];n[j+1]^=mul(g[j],EXP[i])}g=n}
const rs=d=>{const r=new Array(ec).fill(0);for(const b of d){const f=b^r[0];r.shift();r.push(0);if(f)for(let i=0;i<ec;i++)r[i]^=mul(g[i+1],f)}return r};
const nShort=nb-dataCw%nb,base=Math.floor(dataCw/nb),blocks=[],ecs=[];let pos=0;
for(let b=0;b<nb;b++){const len=b<nShort?base:base+1;const d=cw.slice(pos,pos+len);pos+=len;blocks.push(d);ecs.push(rs(d))}
const out=[];for(let i=0;i<base+1;i++)for(const b of blocks)if(i<b.length)out.push(b[i]);
for(let i=0;i<ec;i++)for(const e of ecs)out.push(e[i]);
const N=17+4*v,m=[],fn=[];for(let i=0;i<N;i++){m.push(new Array(N).fill(0));fn.push(new Array(N).fill(false))}
const set=(r,c,val)=>{if(r>=0&&c>=0&&r<N&&c<N){m[r][c]=val?1:0;fn[r][c]=true}};
const finder=(r0,c0)=>{for(let r=-1;r<=7;r++)for(let c=-1;c<=7;c++){const on=r>=0&&r<=6&&c>=0&&c<=6&&(r==0||r==6||c==0||c==6||(r>=2&&r<=4&&c>=2&&c<=4));set(r0+r,c0+c,on)}};
finder(0,0);finder(0,N-7);finder(N-7,0);
for(let i=8;i<N-8;i++){set(6,i,i%2==0);set(i,6,i%2==0)}
const al=ALIGN[v];for(const r of al)for(const c of al){if((r==6&&c==6)||(r==6&&c==al[al.length-1])||(c==6&&r==al[al.length-1]))continue;for(let dr=-2;dr<=2;dr++)for(let dc=-2;dc<=2;dc++)set(r+dr,c+dc,Math.max(Math.abs(dr),Math.abs(dc))!=1)}
for(let i=0;i<15;i++){if(i<6)fn[i][8]=true;else if(i<8)fn[i+1][8]=true;else fn[N-15+i][8]=true;if(i<8)fn[8][N-i-1]=true;else if(i<9)fn[8][15-i-1+1]=true;else fn[8][15-i-1]=true}
set(N-8,8,true);
if(v>=7){for(let i=0;i<18;i++){fn[Math.floor(i/3)][i%3+N-11]=true;fn[i%3+N-11][Math.floor(i/3)]=true}}
let bi=0;const bitAt=()=>{const byte=out[bi>>3];const b=byte===undefined?0:(byte>>(7-(bi&7)))&1;bi++;return b};
let up=true;for(let c=N-1;c>0;c-=2){if(c==6)c--;for(let k=0;k<N;k++){const r=up?N-1-k:k;for(let d=0;d<2;d++){const cc=c-d;if(fn[r][cc])continue;let b=bitAt();if((r+cc)%2==0)b^=1;m[r][cc]=b}}up=!up}
let fb=1<<3;{let rem=fb<<10;for(let i=14;i>=10;i--)if((rem>>i)&1)rem^=0x537<<(i-10);fb=((fb<<10)|rem)^0x5412}
for(let i=0;i<15;i++){const bit=(fb>>i)&1;if(i<6)m[i][8]=bit;else if(i<8)m[i+1][8]=bit;else m[N-15+i][8]=bit;if(i<8)m[8][N-i-1]=bit;else if(i<9)m[8][15-i-1+1]=bit;else m[8][15-i-1]=bit}
if(v>=7){let rem=v<<12;for(let i=17;i>=12;i--)if((rem>>i)&1)rem^=0x1F25<<(i-12);const vb=(v<<12)|rem;for(let i=0;i<18;i++){const bit=(vb>>i)&1;m[Math.floor(i/3)][i%3+N-11]=bit;m[i%3+N-11][Math.floor(i/3)]=bit}}
return{n:N,v:v,m:m,cw:out,ec:ec,nb:nb,fmt:fb}}
function qrSvg(text,px){const q=qrMake(text);if(!q)return '';const n=q.n+8;let d='';for(let r=0;r<q.n;r++)for(let c=0;c<q.n;c++)if(q.m[r][c])d+='M'+(c+4)+' '+(r+4)+'h1v1h-1z';return '<svg xmlns="http://www.w3.org/2000/svg" width="'+(px||200)+'" height="'+(px||200)+'" viewBox="0 0 '+n+' '+n+'" shape-rendering="crispEdges"><rect width="'+n+'" height="'+n+'" fill="#fff"/><path d="'+d+'" fill="#000"/></svg>'}
