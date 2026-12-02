import sys,json,time; sys.path.insert(0,'.')
from cdp import *
L={l.split()[1]:l.split()[2] for l in open('links.txt')}
B='http://127.0.0.1:18090'
res={}
c=Chrome()
def state(name, setup, widths=(1400,360,320)):
    for w in widths:
        c.size(w,900 if w>400 else 740)
        setup()
        time.sleep(.4)
        a=c.audit(); res[f'{name}@{w}']=a; c.shot(f'{name}-{w}')
def open_link(label, settle=1.3): return lambda: c.nav(B+L[label],settle)
try:
    state('C01-both', open_link('both'))
    state('C02-password', open_link('password'))
    def wrong():
        c.nav(B+L['password'],1.0); c.ev("(()=>{const i=document.querySelector('input[type=password]'); const s=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set; s.call(i,'nope'); i.dispatchEvent(new Event('input',{bubbles:true}))})()"); c.click_text('Open'); time.sleep(.8)
    state('C03-password-wrong', wrong)
    state('C04-upload-only', open_link('upload-only'))
    state('C05-download-only', open_link('download-only'))
    state('C06-readonly-root', open_link('readonly-root'))
    state('C07-quota', open_link('quota'))
    state('C08-slow', open_link('slow'))
    state('C09-revoked', open_link('revoked'))
    state('C10-expired', open_link('expired'))
    state('C11-unknown', lambda: c.nav(B+'/s/not-a-real-token-123',1.0))
    state('C12-bare-root', lambda: c.nav(B+'/',1.0))
    def folder(path):
        def f():
            c.nav(B+L['both'],1.2)
            for part in path: c.ev("(()=>{const e=[...document.querySelectorAll('button.dir')].find(b=>b.textContent.includes(%s)); e&&e.click()})()"%json.dumps(part)); time.sleep(.5)
        return f
    state('C13-folder-empty', folder(['empty']))
    state('C14-folder-deep', folder(['a','b','c','d','e','f','g']))
    json.dump(res,open('results1.json','w'),indent=1)
    print('done', len(res))
finally: c.close()
