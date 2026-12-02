import sys,time,json; sys.path.insert(0,'.')
from cdp import *
A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip()
FAKE={"supported":True,"parent":"/shares","mounts":[
 {"mountPoint":"/shares/projects","type":"nfs4","kind":"nfs","source":"nas.example:/export/projects","options":["rw","vers=4.2","hard","proto=tcp","timeo=600"],"readOnly":False,"inside":True,"path":"work","totalBytes":4000000000000,"freeBytes":1250000000000},
 {"mountPoint":"/shares/Office docs","type":"cifs","kind":"smb","source":"//files.example/Office docs","options":["rw","vers=3.1.1","uid=65532","gid=65532","file_mode=0664","dir_mode=0775"],"readOnly":True,"inside":True,"path":"Office docs","totalBytes":900000000000,"freeBytes":100000000000},
 {"mountPoint":"/mnt/ssh","type":"fuse.sshfs","kind":"other","source":"bob@host:/data","options":["rw"],"readOnly":False,"inside":False,"path":"","totalBytes":0,"freeBytes":0}],
 "shares":[{"id":1,"name":"box","path":"/shares/box","readOnly":False,"network":None,"space":{"totalBytes":500000000000,"freeBytes":70000000000}},
 {"id":3,"name":"work","path":"/shares/projects","readOnly":False,"network":{"mountPoint":"/shares/projects","type":"nfs4","kind":"nfs","source":"nas.example:/export/projects","options":[],"readOnly":False},"space":{"totalBytes":4000000000000,"freeBytes":1250000000000}}]}
HOOK="""(()=>{const f=window.fetch; window.fetch=function(u,o){ if(String(u).includes('/api/network-shares')) return Promise.resolve(new Response(JSON.stringify(%s),{status:200,headers:{'Content-Type':'application/json'}})); return f.apply(this,arguments)}})()"""%json.dumps(FAKE)
c=Chrome(); res={}
def login(hash=''):
    c.nav(A+'/',0.4); c.ev(f"sessionStorage.setItem('dropbridge.adminToken',{json.dumps(T)})"); c.nav('about:blank',0.2); c.nav(A+'/'+hash,1.5)
def typein(sel,val): c.ev("""(()=>{const i=document.querySelector(%s); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(i,%s); i.dispatchEvent(new Event('input',{bubbles:true}))})()"""%(json.dumps(sel),json.dumps(val)))
def tosel(label,val): c.ev("""(()=>{const l=[...document.querySelectorAll('form label')].find(x=>x.innerText.trim().startsWith(%s)); const s=l.querySelector('select'); s.value=%s; s.dispatchEvent(new Event('change',{bubbles:true}))})()"""%(json.dumps(label),json.dumps(val)))
try:
    c.cmd('Page.addScriptToEvaluateOnNewDocument',source=HOOK)
    c.size(1000,900); login('#network'); print('title:',c.ev('document.title'))
    print('mounts:',c.ev("[...document.querySelectorAll('.card .row.list .info strong')].map(e=>e.innerText).join(' | ')"))
    print('buttons:',c.ev("[...document.querySelectorAll('.card .actions button')].map(b=>b.innerText).join(' | ')"), '| outside note:', c.ev("document.body.innerText.includes('outside the folder dropbridge shares from')"))
    print('network note shown:', c.ev("document.body.innerText.includes('A folder on a network file system')"))
    print('snippet before input:', c.ev("!!document.querySelector('pre.snippet')"))
    typein('input[placeholder="nas.example or 10.0.0.5"]','nas;rm'); c.ev("document.querySelector('input[placeholder=\"nas.example or 10.0.0.5\"]').dispatchEvent(new Event('blur'))"); time.sleep(.2)
    print('invalid server error:', c.ev("[...document.querySelectorAll('form .err')].map(e=>e.innerText).join(' | ')"))
    typein('input[placeholder="nas.example or 10.0.0.5"]','nas.example'); typein('input[placeholder="/export/projects"]','/export/projects'); typein('input[placeholder="projects"]','projects'); time.sleep(.3)
    print('NFS snippet header:', c.ev("document.querySelector('pre.snippet').innerText.split('\\n').slice(0,6).join(' / ')"))
    c.shot('P7-network-nfs'); 
    for t in ('Kubernetes','Linux host (fstab)'):
        c.ev("[...document.querySelectorAll('.seg button')].find(b=>b.innerText.trim()==%s).click()"%json.dumps(t)); time.sleep(.2); print(t,':',c.ev("document.querySelector('pre.snippet').innerText.split('\\n').filter(l=>l&&!l.startsWith('#')).slice(0,3).join(' / ')"))
    tosel('Type','smb'); typein('input[placeholder="Projects"]','Office docs'); time.sleep(.3); print('SMB first lines:', c.ev("document.querySelector('pre.snippet').innerText.split('\\n').slice(0,4).join(' / ')")); print('smb note:', c.ev("document.body.innerText.includes('The account never goes into these files')"))
    c.ev("window.__w=[]; Object.defineProperty(navigator,'clipboard',{value:{writeText:async(t)=>{window.__w.push(t)}},configurable:true})"); c.click_text('Copy'); time.sleep(.3); print('copied chars:', c.ev("window.__w[0]&&window.__w[0].length"), '| button:', c.ev("[...document.querySelectorAll('button')].find(b=>/Copied/.test(b.innerText))?.innerText"))
    # share this folder -> picker at that path in the Shares view
    login('#network'); c.click_text('Share this folder…'); time.sleep(1.0)
    print('after Share this folder: hash=',repr(c.ev('location.hash')),'| picker open:', c.ev("!![...document.querySelectorAll('h2')].find(h=>h.innerText==='Choose a folder')"), '| crumbs:', c.ev("[...document.querySelectorAll('.crumbs button')].map(b=>b.innerText).join(' > ')"))
    # the Shares view marks the NFS-backed folder
    login(''); time.sleep(.5); print('root pills:', c.ev("[...document.querySelectorAll('.row.list')].filter(r=>/work|box/.test(r.innerText)&&r.querySelector('button')?.innerText.includes('Browse')).map(r=>r.innerText.split('\\n').slice(0,2).join(' ')).join(' || ')"))
    # measure every state
    for scheme in ('light','dark'):
        for w,mob in ((1000,False),(360,True),(320,True)):
            c.scheme(scheme); c.size(w,900 if w>400 else 740,mob); login('#network'); typein('input[placeholder="nas.example or 10.0.0.5"]','nas.example'); typein('input[placeholder="/export/projects"]','/export/projects'); typein('input[placeholder="projects"]','projects'); time.sleep(.3)
            a=c.audit(); res[f'net|{scheme}|{w}']=a; c.shot(f'P7-net-{scheme}-{w}')
    tot={}
    for k,a in res.items():
        for key,n in (('contrast',a.get('lowContrastCount',len(a['lowContrast']))),('small',a.get('smallTargetsCount',len(a['smallTargets']))),('overflow',int(a['overflowX'])),('clipped',len(a['clippedInputs'])),('trunc',a.get('truncatedNoTitleCount',len(a['truncatedNoTitle']))),('noName',len(a['noName']))):
            tot[key]=tot.get(key,0)+n
            if n: print(k,key,n,(a['smallTargets'][:2] if key=='small' else a['noName'][:3] if key=='noName' else a['truncatedNoTitle'][:2] if key=='trunc' else a['clippedChildren'][:2] if key=='overflow' else a['lowContrast'][:2]))
    print('states',len(res),tot)
finally: c.close()
