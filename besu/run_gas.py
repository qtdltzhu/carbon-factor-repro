from network_run import *
import uuid
def hooks(net,attempt):
 original=net.command
 signals=[]
 for i in range(4):
  marker=net.RELEASE/('stop-'+uuid.uuid4().hex)
  signals.append(marker)
 def command(mode,att,i):
  cmd=original(mode,att,i)
  cmd=[s.split('=',1)[0]+'='+signals[i].name if s.startswith('-javaagent:') else s for s in cmd]
  assert any(s.startswith('-javaagent:') for s in cmd)
  return cmd
 net.command=command
 save(W/(attempt+'-stops.json'),[str(s) for s in signals])
def shutdown(tag,owned):
 import ctypes
 from ctypes import wintypes
 ctypes.windll.kernel32.OpenProcess.restype=wintypes.HANDLE
 ctypes.windll.kernel32.CloseHandle.argtypes=[wintypes.HANDLE]
 ctypes.windll.kernel32.GetExitCodeProcess.argtypes=[wintypes.HANDLE,ctypes.POINTER(wintypes.DWORD)]
 rows=load(owned)
 for f in load(W/(tag+'-stops.json')):
  Path(f).touch()
 time.sleep(4)
 def running(pid):
  h=ctypes.windll.kernel32.OpenProcess(0x1000,False,pid)
  if not h:return False
  code=ctypes.c_ulong()
  ctypes.windll.kernel32.GetExitCodeProcess(h,ctypes.byref(code));ctypes.windll.kernel32.CloseHandle(h)
  return code.value==259
 for _ in range(35):
  if not any(running(r['pid']) for r in rows):break
  time.sleep(1)
 hooks=['BesuCommand-Shutdown-Hook' in read(Path(r['data_path'])/'stdout.log') for r in rows]
 save(W/(tag+'-shutdown.json'),dict(hooks=hooks,pids=[r['pid'] for r in rows],time=time.time()))
 print('shutdown',hooks,flush=True)
 if any(running(r['pid']) for r in rows):raise RuntimeError('check owned JVM shutdown')
def launch():
 d=C/'B0';e=C/'对照'
 paths=[d/'prestate/alloc.json',d/'frontier/P1/alloc.json',*sorted((d/'frontier-fine').glob('*/alloc.json')),e/'accounts-public.json',e/'contracts-public-alloc.json']
 assert len(paths)==8
 tag='gas01'
 hooks(net,tag)
 h=deploy('formal',tag,paths)
 save(d/'live-authorized.json',dict(RPC='http://127.0.0.1:38545',GenesisHash=h['genesis_hash'],ChainID=2026111503,Formal=True))
 os.environ['BATCH3_ACCEPTED_GENESIS']=h['genesis_hash']
 for label,cmd in [('atomic',[P/'gas.exe','--mode','live']),('locked',[P/'locked.exe','live'])]+[(f,[P/'gas.exe','--mode','bound:'+f]) for f in ['P1','P3A-low','P3A-high','P3B-low','P3B-high']]:
  print('running',label,flush=True)
  with (W/(label+'-live.log')).open('xb') as log:
   run(*cmd,stdout=log,stderr=log)
  save(W/(label+'-stage.json'),dict(step=label,command=list(map(str,cmd)),code=0,utc=net.utc(),genesis=h['genesis_hash'],next='continue verification'))
 print('all probes complete',flush=True)
