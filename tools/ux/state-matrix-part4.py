import sys,json,time,urllib.request; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'; A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip(); FT=open('fr/admin.tok').read().strip()
def admin(method,path,body=None):
    r=urllib.request.Request(A+path,method=method,data=json.dumps(body).encode() if body is not None else None,headers={'Authorization':'Bearer '+T,'X-Dropbridge':'1','Content-Type':'application/json'})
    with urllib.request.urlopen(r) as f: d=f.read(); return json.loads(d) if d else None
res={}; notes={}
c=Chrome()
def rec(name,widths=(1400,360,320)):
    for w in widths:
        c.size(w,900 if w>400 else 740); time.sleep(.3)
        res[f'{name}@{w}']=c.audit(); c.shot(f'{name}-{w}')
def login(base,tok):
    c.nav(base+'/',0.6); c.ev(f"sessionStorage.setItem('dropbridge.adminToken',{json.dumps(tok)})"); c.nav(base+'/',1.2)
try:
    # --- gate states on the customer page
    admin('POST','/api/closing',{'action':'set','minutes':30})
    c.cmd('Network.clearBrowserCookies'); c.nav(B+L['both'],1.3); notes['closing-soon']=c.ev("document.querySelector('.notice')?.innerText"); rec('G1-closing-soon',(1400,360))
    admin('POST','/api/closing',{'action':'close'})
    c.nav(B+'/',1.0); notes['closed-bare']=c.ev('document.body.innerText.slice(0,250)')
    c.cmd('Network.clearBrowserCookies'); c.nav(B+L['both'],1.0); notes['closed-link']=c.ev('document.body.innerText.slice(0,250)'); rec('G2-closed',(1400,360))
    admin('POST','/api/closing',{'action':'never'})
    # --- admin: first run (empty) then populated
    login('http://127.0.0.1:18093',FT); notes['admin-firstrun']=c.ev('document.body.innerText.slice(0,700)'); rec('A1-firstrun')
    login(A,T); rec('A2-populated'); notes['admin-populated']=c.ev('document.body.innerText.slice(0,900)')
    c.click_text('New link…'); time.sleep(.5); rec('A3-newlink-form',(1400,360,320))
    c.nav(A+'/',1.2); c.click_text('Add folder…'); time.sleep(1); rec('A4-folder-picker',(1400,360))
    c.nav(A+'/',1.2); c.click_text('Show activity log'); time.sleep(1); rec('A5-activity',(1400,360))
    c.nav(A+'/',1.2); rec('A6-login-screen',(1400,))  # token still in session; skip
    # keyboard on admin: first 10 tab stops
    c.size(1400,900); c.nav(A+'/',1.2); c.ev('document.activeElement.blur()'); seq=[]
    for i in range(12):
        c.tab(); time.sleep(.06); seq.append(c.ev("(()=>{const e=document.activeElement; return (e.tagName+' '+(e.innerText||e.getAttribute('aria-label')||e.placeholder||'').trim().slice(0,24))})()"))
    notes['admin-tab-order']=seq
    json.dump({'res':res,'notes':notes},open('results4.json','w'),indent=1)
    print(json.dumps(notes,indent=1)[:4000])
finally:
    admin('POST','/api/closing',{'action':'never'}); c.close()
