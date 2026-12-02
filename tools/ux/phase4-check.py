import sys,time,json; sys.path.insert(0,'.')
from cdp import *
A='http://127.0.0.1:18091'; F='http://127.0.0.1:18093'; T=open('admin.tok').read().strip(); FT=open('fr/admin.tok').read().strip()
res={}
c=Chrome()
def login(base,tok): c.nav(base+'/',0.4); c.ev(f"sessionStorage.setItem('dropbridge.adminToken',{json.dumps(tok)})"); c.nav(base+'/',1.2)
def rec(name,scheme,w,mob):
    c.scheme(scheme); c.size(w,900 if w>400 else 740,mob); time.sleep(.3)
    a=c.audit(); res[f'{name}|{scheme}|{w}']=a; c.shot(f'P4-{name}-{scheme}-{w}')
try:
    c.ev("localStorage.removeItem('dropbridge.hideSetup')") if False else None
    for scheme in ('light','dark'):
        for w,mob in ((1400,False),(360,True),(320,True)):
            c.scheme(scheme); c.size(w,900 if w>400 else 740,mob)
            login(F,FT); rec('firstrun',scheme,w,mob)
            login(A,T); rec('populated',scheme,w,mob)
            c.click_text('Show activity log'); time.sleep(.8); rec('activity',scheme,w,mob)
            login(A,T); c.ev("(()=>{const row=[...document.querySelectorAll('.card .row')].find(r=>r.innerText.includes('slow')); [...row.querySelectorAll('button')].find(b=>b.innerText.trim()==='Edit').click()})()"); time.sleep(.4); rec('edit',scheme,w,mob)
    tot={}
    for k,a in res.items():
        for key,n in (('contrast',a.get('lowContrastCount',len(a['lowContrast']))),('small',a.get('smallTargetsCount',len(a['smallTargets']))),('overflow',int(a['overflowX'])),('clipped',len(a['clippedInputs'])),('trunc',a.get('truncatedNoTitleCount',len(a['truncatedNoTitle']))),('noName',len(a['noName']))):
            tot[key]=tot.get(key,0)+n
            if n and key in ('overflow','contrast','small','clipped','noName'): print(k,key,n,a['clippedChildren'][:2] if key=='overflow' else '')
    print('states',len(res),tot)
    json.dump(res,open('results-p4.json','w'))
finally: c.close()
