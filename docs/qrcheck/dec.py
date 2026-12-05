import json
r=json.load(open('out.json'))
CAP=[0,17,32,53,78,106,134,154,192,230,271]
ALIGN={1:[],2:[6,18],3:[6,22],4:[6,26],5:[6,30],6:[6,34],7:[6,22,38],8:[6,24,42],9:[6,26,46],10:[6,28,50]}
# GF
exp=[0]*512;log=[0]*256;x=1
for i in range(255):
    exp[i]=x;log[x]=i;x<<=1
    if x&256:x^=0x11d
for i in range(255,512):exp[i]=exp[i-255]
def mul(a,b):return 0 if a==0 or b==0 else exp[log[a]+log[b]]
def polyrem_zero(cwblock,ec):
    # syndromes: codeword poly evaluated at alpha^0..ec-1 must be all 0
    for i in range(ec):
        s=0
        for c in cwblock: s=mul(s,exp[i])^c
        if s: return False
    return True
ok=True
for case in r:
    N=case['n'];v=case['v'];m=case['m'];t=case['t']
    # function mask built independently
    f=[[False]*N for _ in range(N)]
    def box(r0,c0,h,w):
        for a in range(r0,r0+h):
            for b in range(c0,c0+w):
                if 0<=a<N and 0<=b<N:f[a][b]=True
    box(0,0,9,9);box(0,N-8,9,8);box(N-8,0,8,9)
    for i in range(N):f[6][i]=True;f[i][6]=True
    al=ALIGN[v]
    for a in al:
        for b in al:
            if (a==6 and b==6) or (a==6 and b==al[-1]) or (b==6 and a==al[-1]):continue
            box(a-2,b-2,5,5)
    if v>=7:box(0,N-11,6,3);box(N-11,0,3,6)
    # format read (copy 1 around top-left) per spec: bits 14..0
    fmt=0
    cells=[(8,0),(8,1),(8,2),(8,3),(8,4),(8,5),(8,7),(8,8),(7,8),(5,8),(4,8),(3,8),(2,8),(1,8),(0,8)]
    for k,(a,b) in enumerate(cells): fmt=(fmt<<1)|m[a][b]
    fmt^=0x5412
    assert (fmt>>13)==1 and ((fmt>>10)&7)==0, ("format ecl/mask",bin(fmt))
    # second copy must agree
    cells2=[(N-1,8),(N-2,8),(N-3,8),(N-4,8),(N-5,8),(N-6,8),(N-7,8),(8,N-8),(8,N-7),(8,N-6),(8,N-5),(8,N-4),(8,N-3),(8,N-2),(8,N-1)]
    f2=0
    for a,b in cells2: f2=(f2<<1)|m[a][b]
    assert (f2^0x5412)==fmt,"format copies differ"
    assert m[N-8][8]==1,"dark module"
    bits=[];up=True;c=N-1
    while c>0:
        if c==6:c-=1
        rows=range(N-1,-1,-1) if up else range(N)
        for a in rows:
            for b in (c,c-1):
                if not f[a][b]:
                    bit=m[a][b]^(1 if (a+b)%2==0 else 0);bits.append(bit)
        up=not up;c-=2
    cws=[int(''.join(map(str,bits[i:i+8])),2) for i in range(0,len(bits)-len(bits)%8,8)]
    TOT=[0,26,44,70,100,134,172,196,242,292,346]
    cws=cws[:TOT[v]]
    ec=case['ec'];nb=case['nb'];dataCw=TOT[v]-ec*nb
    nShort=nb-dataCw%nb;base=dataCw//nb
    sizes=[base if b<nShort else base+1 for b in range(nb)]
    blocks=[[] for _ in range(nb)];i=0
    for k in range(base+1):
        for b in range(nb):
            if k<sizes[b]:blocks[b].append(cws[i]);i+=1
    ecb=[[] for _ in range(nb)]
    for k in range(ec):
        for b in range(nb):ecb[b].append(cws[i]);i+=1
    for b in range(nb):
        assert polyrem_zero(blocks[b]+ecb[b],ec),"RS syndrome nonzero"
    data=[x for b in blocks for x in b]
    s=''.join(format(x,'08b') for x in data)
    assert s[:4]=='0100'
    ln=int(s[4:12],2) if v<=9 else int(s[4:20],2)
    off=12 if v<=9 else 20
    txt=bytes(int(s[off+8*k:off+8*k+8],2) for k in range(ln)).decode()
    assert txt==t,(txt[:20],t[:20])
    print('OK v%d len %d'%(v,ln))
