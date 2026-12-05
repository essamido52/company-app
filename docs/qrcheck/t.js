eval(require('fs').readFileSync('/tmp/qr/qr.js','utf8')+';globalThis.qrMake=qrMake;globalThis.qrSvg=qrSvg');
const cases=["http://192.168.1.5:8080","http://10.0.0.12:8080/chat","A".repeat(60),"x".repeat(120),"y".repeat(200),"z".repeat(271)];
const res=cases.map(t=>{const q=qrMake(t);return{t:t,v:q.v,n:q.n,m:q.m,fmt:q.fmt.toString(2).padStart(15,'0'),ec:q.ec,nb:q.nb}});
console.log(JSON.stringify(res));
