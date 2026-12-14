from pathlib import Path
from datetime import datetime,timezone
import os,sys,subprocess,time,traceback,collections,json,statistics,zipfile
from schedule import OUT,BASE,CODE,ROOT,save,load,sig,freeze
t=lambda:datetime.now(timezone.utc).isoformat()
def validate_manifest():
 plan=freeze(); fixture=load(BASE/"夹具"/"fixtures-public.json"); live=load(BASE/"夹具"/"fixture-live.json");n=load(BASE/"网络"/"identity.json")
 assert live["status"]=="passed" and int(n["chain_id"])==2026111504
 occ=collections.Counter((q["round"],q["arm"],q["c"],q["d"]) for q in plan["formal"]);assert len(occ)==75 and set(occ.values())=={1}
 shell=["go","version","-m",str(OUT/"runner-amd64.exe")];info={"time":t(),"exe_sha256":sig(OUT/"runner-amd64.exe"),"buildinfo":subprocess.check_output(shell,text=True,encoding="utf8"),"source_sha256":{p.name:sig(p) for p in CODE.iterdir() if p.is_file() and p.suffix in (".go",".json")},"schedule_sha256":sig(OUT/"schedule.json"),"fixture_sha256":sig(BASE/"夹具"/"fixtures-public.json"),"deployment_sha256":sig(BASE/"夹具"/"fixture-live.json"),"network_sha256":sig(BASE/"网络"/"identity.json"),"workload":"fixed localhost, Shanghai QBFT block >=4 different validators, 2s and known signer/target for each non-overlapping cell experiment","transport":"HTTP/1.1 persistent; same Geth go rpc client for ordered broadcasts/whole-phase 200ms receipt-poll batches of up to 100 on validator1; 8 independent workers verify on other validator. Service queue not included in cap. No transport compression, no forced OS cache clearing. Fresh process and transport per cell, 100 warmups immediately before formal sample in same process."}
 save(OUT/"runtime.json",info)
 with zipfile.ZipFile(OUT/"runner-source.zip","w",compression=zipfile.ZIP_DEFLATED) as z:
  for p in sorted(CODE.iterdir()):
   if p.is_file() and p.suffix in (".go",".json",".py"):z.write(p,p.name)
 return plan
def unit(q,phase):
 return OUT/phase/f"r{q['round']:02d}"/q["id"]
def exec_one(q,phase):
 d=unit(q,phase); uid=f"{phase}-r{q['round']:02d}-{q['id']}";status=d/"cell-status.json"
 if status.exists():
  st=load(status); assert st["status"]=="complete";return st
 if d.exists():raise RuntimeError("interrupted existing unit; preserve for explicit recovery: "+str(d))
 cmd=[str(OUT/"runner-amd64.exe"),"--phase",phase,"--round",str(q["round"]),"--arm",q["arm"],"--c",str(q["c"]),"--d",str(q["d"])]
 log_dir=OUT/"process";log_dir.mkdir(exist_ok=True)
 with (log_dir/(uid+".log")).open("xb") as log:
  r=subprocess.run(cmd,cwd=ROOT,env=dict(os.environ,GOMAXPROCS="4",GOGC="100"),stdout=log,stderr=subprocess.STDOUT)
 if r.returncode!=0:raise RuntimeError(f"native unit failed {uid}/{r.returncode}; archived live files and log")
 st=load(status); assert st["status"]=="complete";return st
