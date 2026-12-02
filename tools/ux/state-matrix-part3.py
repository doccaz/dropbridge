import sys,json,time,urllib.request; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'; A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip()
def admin(method,path,body=None):
    r=urllib.request.Request(A+path,method=method,data=json.dumps(body).encode() if body is not None else None,headers={'Authorization':'Bearer '+T,'X-Dropbridge':'1','Content-Type':'application/json'})
    with urllib.request.urlopen(r) as f: d=f.read(); return json.loads(d) if d else None
res={}; notes={}
c=Chrome()
def upload(path):
    doc=c.cmd('DOM.getDocument',depth=1)['root']['nodeId']
    n=c.cmd('DOM.querySelector',nodeId=doc,selector='input[type=file]:not([webkitdirectory])')['nodeId']
    c.cmd('DOM.setFileInputFiles',files=[path],nodeId=n)
def rec(name,widths=(1400,360,320)):
    for w in widths:
        c.size(w,900 if w>400 else 740); time.sleep(.3)
        res[f'{name}@{w}']=c.audit(); c.shot(f'{name}-{w}')
def tray(): return c.ev("(()=>{const t=document.querySelector('.tray'); return t? t.innerText.replace(/\\n+/g,' | '):'(no tray)'})()")
try:
    S='/tmp/claude-1000/uxtest/up/'
    c.cmd('Network.clearBrowserCookies'); c.size(1400,900)
    # a. uploading / b. paused / c. canceled on the slow link
    c.nav(B+L['slow'],1.3); upload(S+'slow-2mb.bin'); time.sleep(4)
    notes['T1-uploading']=tray(); rec('T1-uploading')
    c.size(1400,900); c.click_text('Pause'); time.sleep(2.5)
    notes['T2-paused']=tray(); rec('T2-paused')
    c.size(1400,900); notes['tray-aria']=c.ev("JSON.stringify([...document.querySelectorAll('.tray [role],.tray [aria-label],.tray progress')].map(e=>e.outerHTML.slice(0,90)))")
    c.click_text('Cancel'); time.sleep(1.5)
    notes['T3-canceled']=tray(); rec('T3-canceled')
    # d. failed (quota)
    c.nav(B+L['quota'],1.3); upload(S+'over-quota-4mb.bin'); time.sleep(3)
    notes['T4-failed']=tray(); rec('T4-failed')
    # e. done
    c.nav(B+L['both'],1.3); upload(S+'small.bin'); time.sleep(3)
    notes['T5-done']=tray(); rec('T5-done')
    # f. session ended: a throwaway link, revoked while the page is open
    l=admin('POST','/api/links',{'label':'ended','rootId':1,'mode':'both','expiresHours':2})
    c.cmd('Network.clearBrowserCookies'); c.nav(B+l['path'],1.3)
    admin('DELETE',f"/api/links/{l['id']}")
    c.click_text('Home'); time.sleep(1.2)
    notes['T6-session-ended-text']=c.ev('document.body.innerText.slice(0,300)'); rec('T6-session-ended',(1400,360))
    json.dump({'res':res,'notes':notes},open('results3.json','w'),indent=1)
    print(json.dumps(notes,indent=1)[:3500])
finally: c.close()
