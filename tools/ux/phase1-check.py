import sys,time,json,urllib.request; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'; A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip()
def admin(m,p,b=None):
    r=urllib.request.Request(A+p,method=m,data=json.dumps(b).encode() if b is not None else None,headers={'Authorization':'Bearer '+T,'X-Dropbridge':'1','Content-Type':'application/json'})
    with urllib.request.urlopen(r) as f: d=f.read(); return json.loads(d) if d else None
c=Chrome(); out={}
def upload(path):
    doc=c.cmd('DOM.getDocument',depth=1)['root']['nodeId']; n=c.cmd('DOM.querySelector',nodeId=doc,selector='input[type=file]:not([webkitdirectory])')['nodeId']; c.cmd('DOM.setFileInputFiles',files=[path],nodeId=n)
try:
    for w in (360,320):
        c.size(w,740); c.nav(B+L['both'],1.3)
        out[f'rows@{w}']=c.ev("""JSON.stringify({heading:(()=>{const h=document.querySelector('h1'); return {text:h.innerText, clipped:h.scrollWidth>h.clientWidth+1}})(), names:[...document.querySelectorAll('.files .row .name')].map(n=>({t:n.innerText.slice(0,30), clipped:n.scrollWidth>n.clientWidth+1, h:Math.round(n.getBoundingClientRect().height)})).slice(0,12), overflow:document.documentElement.scrollWidth>innerWidth, title:document.title})""")
        c.shot(f'P1-rows-{w}')
    c.size(360,740); c.cmd('Network.clearBrowserCookies'); c.nav(B+L['both'],1.3); upload('/tmp/claude-1000/uxtest/up/small.bin'); time.sleep(2.5)
    out['tray-overlap@360']=c.ev("""(()=>{window.scrollTo(0,document.documentElement.scrollHeight); const t=document.querySelector('.tray').getBoundingClientRect(); const rows=[...document.querySelectorAll('.files .row')]; const last=rows[rows.length-1].getBoundingClientRect(); return JSON.stringify({trayTop:Math.round(t.top), lastRowBottom:Math.round(last.bottom), hiddenPx:Math.max(0,Math.round(last.bottom-t.top))})})()""")
    c.shot('P1-tray-360')
    l=admin('POST','/api/links',{'label':'ended','rootId':1,'mode':'both','expiresHours':2}); c.cmd('Network.clearBrowserCookies'); c.nav(B+l['path'],1.3); admin('DELETE',f"/api/links/{l['id']}"); c.click_text('Home'); time.sleep(1)
    out['ended-header']=c.ev("JSON.stringify({h1:document.querySelector('h1').innerText, copy:!![...document.querySelectorAll('header button')].length, badge:!!document.querySelector('.badge'), title:document.title})")
    admin('POST','/api/closing',{'action':'close'}); c.cmd('Network.clearBrowserCookies'); c.nav(B+L['both'],1.2)
    out['closed-link']=c.ev("document.body.innerText.slice(0,200)"); c.shot('P1-closed-link-360')
    admin('POST','/api/closing',{'action':'never'})
    for k,v in out.items(): print(k,v)
finally:
    admin('POST','/api/closing',{'action':'never'}); c.close()
