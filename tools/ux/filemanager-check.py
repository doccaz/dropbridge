import sys,time,json; sys.path.insert(0,'.')
from cdp import *
A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip()
c=Chrome(); res={}
def go(w,mob,scheme):
    c.scheme(scheme); c.size(w,900 if w>400 else 740,mob)
    c.nav(A+'/',0.4); c.ev(f"sessionStorage.setItem('dropbridge.adminToken',{json.dumps(T)})"); c.nav('about:blank',0.2); c.nav(A+'/#files/3',1.5)
def clickaria(label): return c.ev("(()=>{const b=document.querySelector('button[aria-label=%s]'); if(!b) return false; b.click(); return true})()"%json.dumps(label))
def clicktext(t): return c.ev("(()=>{const b=[...document.querySelectorAll('.fm button')].find(b=>b.innerText.trim()===%s); if(!b) return false; b.click(); return true})()"%json.dumps(t))
def rec(name,scheme,w):
    time.sleep(.3); a=c.audit(); res[f'{name}|{scheme}|{w}']=a; c.shot(f'P6-{name}-{scheme}-{w}')
try:
    for scheme in ('light','dark'):
        for w,mob in ((1000,False),(360,True),(320,True)):
            go(w,mob,scheme); rec('list',scheme,w)
            clickaria('Move readme.txt') or clickaria('Move Contracts'); time.sleep(.6); rec('move',scheme,w)
            go(w,mob,scheme); clickaria('Delete Contracts'); time.sleep(.2); rec('confirm',scheme,w)
            clicktext('Yes, delete'); time.sleep(.8); rec('linked',scheme,w)
            go(w,mob,scheme); clicktext('Trash') or clicktext('Trash (1)'); time.sleep(.6); rec('trash',scheme,w)
            go(w,mob,scheme); clickaria('Rename Photos'); time.sleep(.3); rec('rename',scheme,w)
            go(w,mob,scheme); clicktext('New folder'); time.sleep(.3); rec('mkdir',scheme,w)
    tot={}
    for k,a in res.items():
        for key,n in (('contrast',a.get('lowContrastCount',len(a['lowContrast']))),('small',a.get('smallTargetsCount',len(a['smallTargets']))),('overflow',int(a['overflowX'])),('clipped',len(a['clippedInputs'])),('trunc',a.get('truncatedNoTitleCount',len(a['truncatedNoTitle']))),('noName',len(a['noName']))):
            tot[key]=tot.get(key,0)+n
            if n: print(k,key,n,(a['smallTargets'][:2] if key=='small' else a['noName'][:2] if key=='noName' else a['truncatedNoTitle'][:2] if key=='trunc' else a['clippedChildren'][:2] if key=='overflow' else a['lowContrast'][:2]))
    print('states',len(res),tot)
finally: c.close()
