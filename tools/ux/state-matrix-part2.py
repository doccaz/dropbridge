import sys,json,time; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'
res={}; notes={}
c=Chrome()
def rec(name,w=None):
    a=c.audit(); res[name]=a; c.shot(name)
try:
    # --- no session at all: bare root in a clean browser
    c.cmd('Network.clearBrowserCookies'); c.size(1400,900)
    c.nav(B+'/',1.0); notes['bare-root-text']=c.ev('document.body.innerText')
    for w in (1400,360): c.size(w,900 if w>400 else 740); rec(f'C12b-bare-root-nosession-{w}')
    # --- keyboard: tab order + focus visibility on the ready page
    c.size(1400,900); c.nav(B+L['both'],1.3)
    c.ev("document.activeElement.blur()")
    seq=[]
    for i in range(14):
        c.tab(); time.sleep(.08)
        seq.append(c.ev("""(()=>{const e=document.activeElement; if(!e||e===document.body) return 'BODY'; const s=getComputedStyle(e); const vis = (s.outlineStyle!=='none' && parseFloat(s.outlineWidth)>0) || s.boxShadow!=='none'; return JSON.stringify({el:e.tagName.toLowerCase()+(e.className?'.'+String(e.className).split(' ')[0]:''), text:(e.innerText||e.getAttribute('aria-label')||e.title||'').trim().slice(0,28), focusVisible:vis, outline:s.outlineStyle+' '+s.outlineWidth+' '+s.outlineColor})})()"""))
    notes['tab-order']=seq
    # --- 5000-entry folder
    c.nav(B+L['both'],1.3)
    t0=time.time()
    c.ev("(()=>{const e=[...document.querySelectorAll('button.dir')].find(b=>b.textContent.includes('many')); e.click()})()")
    for _ in range(100):
        n=c.ev("document.querySelectorAll('.files .row').length")
        if n>=5000: break
        time.sleep(.1)
    notes['many']={'rows':n,'seconds_to_render':round(time.time()-t0,2),'docHeight':c.ev('document.documentElement.scrollHeight'),'domNodes':c.ev('document.getElementsByTagName("*").length')}
    api=c.ev("fetch('/api/files?path=many').then(async r=>{const j=await r.json(); return JSON.stringify({status:r.status,len:j.length,bytes:(JSON.stringify(j)).length})})")
    notes['many-api']=api
    # scroll jank proxy: time for 20 scroll steps
    notes['many-scroll-ms']=c.ev("(async()=>{const t=performance.now(); for(let i=0;i<20;i++){window.scrollBy(0,2000); await new Promise(r=>requestAnimationFrame(r))} return Math.round(performance.now()-t)})()")
    c.size(1400,900); c.ev("window.scrollTo(0,0)"); c.shot('C15-many-1400')
    # --- preview dialog + focus return
    c.nav(B+L['both'],1.3)
    c.ev("(()=>{const r=[...document.querySelectorAll('.files .row')].find(r=>r.innerText.startsWith('photo.png')); r.querySelector('button').id='pv-btn'; r.querySelector('button').focus(); r.querySelector('button').click()})()"); time.sleep(1)
    notes['dialog-open-focus']=c.ev("(()=>{const e=document.activeElement; return e.tagName+' '+(e.textContent||'').trim().slice(0,20)})()")
    for w in (1400,360): c.size(w,900 if w>400 else 740); rec(f'C16-preview-{w}')
    c.key('Escape','Escape',27); time.sleep(.5)
    notes['dialog-closed-focus']=c.ev("(()=>{const e=document.activeElement; return e.tagName+' id='+e.id+' '+(e.textContent||'').trim().slice(0,20)})()")
    json.dump({'res':res,'notes':notes},open('results2.json','w'),indent=1)
    print(json.dumps(notes,indent=1)[:3500])
finally: c.close()
