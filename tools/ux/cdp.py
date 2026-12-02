import json, subprocess, time, os, base64, shutil, urllib.request, websocket
import os
S=os.environ.get('UX_DIR','/tmp/dropbridge-ux')
class Chrome:
    def __init__(self, port=9333):
        prof=f'{S}/chrome-profile'; shutil.rmtree(prof, ignore_errors=True)
        self.p=subprocess.Popen(['google-chrome','--headless=new',f'--remote-debugging-port={port}',f'--user-data-dir={prof}','--no-first-run','--no-default-browser-check','--disable-gpu','--hide-scrollbars=false','about:blank'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        for _ in range(80):
            try:
                tabs=json.load(urllib.request.urlopen(f'http://127.0.0.1:{port}/json')); ws=[t for t in tabs if t['type']=='page'][0]['webSocketDebuggerUrl']; break
            except Exception: time.sleep(.25)
        self.ws=websocket.create_connection(ws,timeout=60,max_size=None); self.i=0; self.events=[]
        for d in ('Page','Runtime','DOM','Network'): self.cmd(f'{d}.enable')
    def cmd(self,method,**params):
        self.i+=1; self.ws.send(json.dumps({'id':self.i,'method':method,'params':params}))
        while True:
            m=json.loads(self.ws.recv())
            if m.get('id')==self.i:
                if 'error' in m: raise RuntimeError(f"{method}: {m['error']}")
                return m.get('result',{})
            self.events.append(m)
    def wait_event(self,name,timeout=15):
        t=time.time()
        while time.time()-t<timeout:
            for k,m in enumerate(self.events):
                if m.get('method')==name: self.events.pop(k); return m
            self.ws.settimeout(.5)
            try: self.events.append(json.loads(self.ws.recv()))
            except Exception: pass
        return None
    def nav(self,url,settle=1.0):
        self.events=[]; self.cmd('Page.navigate',url=url); self.wait_event('Page.loadEventFired'); time.sleep(settle)
    def ev(self,expr,wait=True):
        r=self.cmd('Runtime.evaluate',expression=expr,returnByValue=True,awaitPromise=wait)
        if 'exceptionDetails' in r: raise RuntimeError(r['exceptionDetails'].get('exception',{}).get('description',r['exceptionDetails']))
        return r['result'].get('value')
    def size(self,w,h=800,mobile=False):
        self.cmd('Emulation.setDeviceMetricsOverride',width=w,height=h,deviceScaleFactor=1,mobile=mobile)
    def shot(self,name,full=False):
        r=self.cmd('Page.captureScreenshot',format='png',captureBeyondViewport=full); open(f'{S}/shots/{name}.png','wb').write(base64.b64decode(r['data']))
    def audit(self):
        return json.loads(self.ev("""(async()=>{ if(!window.uxAudit) await new Promise(r=>{const s=document.createElement('script');s.src='/ux-audit.js';s.onload=r;document.head.appendChild(s)}); return JSON.stringify(uxAudit()) })()"""))
    def key(self,key,code=None,vk=None,shift=False):
        mod=8 if shift else 0
        for t in ('rawKeyDown','keyUp'): self.cmd('Input.dispatchKeyEvent',type=t,key=key,code=code or key,windowsVirtualKeyCode=vk or 0,modifiers=mod)
    def tab(self,shift=False): self.key('Tab','Tab',9,shift)
    def click_text(self,text,sel='button'):
        return self.ev("(()=>{const e=[...document.querySelectorAll(%s)].find(b=>b.textContent.trim()===%s); if(!e) return false; e.click(); return true})()"%(json.dumps(sel),json.dumps(text)))
    def close(self):
        try: self.cmd('Browser.close')
        except Exception: pass
        time.sleep(.5); self.p.kill()
