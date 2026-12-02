import sys,time,json,urllib.request; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'; A='http://127.0.0.1:18091'; T=open('admin.tok').read().strip()
c=Chrome(); res={}
def upload(path):
    doc=c.cmd('DOM.getDocument',depth=1)['root']['nodeId']; n=c.cmd('DOM.querySelector',nodeId=doc,selector='input[type=file]:not([webkitdirectory])')['nodeId']; c.cmd('DOM.setFileInputFiles',files=[path],nodeId=n)
def admin_login(): c.nav(A+'/',0.5); c.ev(f"sessionStorage.setItem('dropbridge.adminToken',{json.dumps(T)})"); c.nav(A+'/',1.2)
U='/tmp/claude-1000/uxtest/up/'
def rec(name,scheme,w,mobile=False):
    c.scheme(scheme); c.size(w,740 if w<500 else 900,mobile); time.sleep(.35)
    a=c.audit(); res[f'{name}|{scheme}|{w}{"|touch" if mobile else ""}']=a; c.shot(f'P2-{name}-{scheme}-{w}')
try:
    for scheme in ('light','dark'):
        for w,mob in ((1400,False),(360,True)):
            c.scheme(scheme); c.size(w,740 if w<500 else 900,mob); c.cmd('Network.clearBrowserCookies')
            c.nav(B+L['password'],1.0); rec('password',scheme,w,mob)
            c.nav(B+L['password'],1.0); c.ev("(()=>{const i=document.querySelector('input[type=password]'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(i,'x'); i.dispatchEvent(new Event('input',{bubbles:true}))})()"); c.click_text('Open'); time.sleep(.7); rec('password-wrong',scheme,w,mob)
            c.nav(B+L['both'],1.3); rec('ready',scheme,w,mob)
            c.nav(B+L['upload-only'],1.2); rec('upload-only',scheme,w,mob)
            c.nav(B+L['both'],1.2); c.ev("(()=>{const r=[...document.querySelectorAll('.files .row')].find(r=>r.innerText.startsWith('photo.png')); r.querySelector('button').click()})()"); time.sleep(.8); rec('preview',scheme,w,mob); c.key('Escape','Escape',27); time.sleep(.3)
            c.nav(B+L['slow'],1.2); upload(U+'slow-2mb.bin'); time.sleep(3); rec('uploading',scheme,w,mob)
            c.click_text('Pause'); time.sleep(1.8); rec('paused',scheme,w,mob); c.click_text('Cancel'); time.sleep(1)
            c.nav(B+L['quota'],1.2); upload(U+'over-quota-4mb.bin'); time.sleep(2.5); rec('failed',scheme,w,mob)
            c.nav(B+L['both'],1.2); upload(U+'small.bin'); time.sleep(2.5); rec('done',scheme,w,mob)
            c.nav(B+L['revoked'],1.0); rec('unavailable',scheme,w,mob)
            admin_login(); rec('admin',scheme,w,mob)
            c.click_text('New link…'); time.sleep(.4); rec('admin-form',scheme,w,mob)
            admin_login(); c.click_text('Add folder…'); time.sleep(1); rec('admin-picker',scheme,w,mob)
            admin_login(); c.click_text('Show activity log'); time.sleep(1); rec('admin-activity',scheme,w,mob)
    json.dump(res,open('results-p2.json','w'),indent=1)
    tot={'contrast':0,'small':0,'overflow':0}
    for k,a in res.items():
        lc=a.get('lowContrastCount',len(a['lowContrast'])); sm=a.get('smallTargetsCount',len(a['smallTargets']))
        if lc or sm or a['overflowX']: print(k,'contrast:',lc,[ (x['el'][:26],x['ratio']) for x in a['lowContrast']][:3],'small:',sm,[(x['el'][:22],x['w'],x['h']) for x in a['smallTargets']][:3],'overflow' if a['overflowX'] else '')
        tot['contrast']+=lc; tot['small']+=sm; tot['overflow']+=int(a['overflowX'])
    print('states',len(res),tot)
finally: c.close()
