from pathlib import Path
from collections import Counter
from datetime import datetime,timezone
import json,hashlib
BASE=Path("@RUNS@/第四批实验_E12_20261115");OUT=BASE/"采集";CODE=Path(__file__).resolve().parent;ROOT=CODE.parents[3]
def save(path,data):
 path.parent.mkdir(parents=True,exist_ok=True);tmp=path.with_suffix(path.suffix+".partial");tmp.write_text(json.dumps(data,ensure_ascii=False,indent=2)+"\n",encoding="utf8");tmp.replace(path)
def load(p):return json.loads(p.read_text(encoding="utf-8-sig"))
def sig(p):
 with p.open("rb") as f:return hashlib.file_digest(f,"sha256").hexdigest()
def cell(arm,c,d):return dict(arm=arm,c=c,d=d,id=f"{arm}-c{c:03d}-d{d:03d}")
def freeze():
 out=OUT/"schedule.json"
 if out.exists():return load(out)
 canon=[cell("B0",10,1),cell("READ",50,200),cell("B2",100,0),cell("B0",50,200),cell("READ",100,1),cell("B2",10,0),cell("B0",100,200),cell("READ",10,1),cell("B0",50,1),cell("READ",100,200),cell("B2",50,0),cell("B0",100,1),cell("READ",10,200),cell("B0",10,200),cell("READ",50,1)]
 assert len({q['id'] for q in canon})==15
 schedule=[]
 for r in range(1,6):
  offset=(r-1)*3;rr=canon[offset:]+canon[:offset];rr=rr if r%2 else rr[::-1]
  schedule.extend(dict(round=r,position=j+1,**x) for j,x in enumerate(rr))
 pilot=[dict(round=0,position=i+1,**x) for i,x in enumerate([cell("B0",10,1),cell("B2",10,0),cell("READ",10,1),cell("B0",50,200),cell("B2",50,0),cell("READ",50,200),cell("B0",100,1),cell("B0",100,200),cell("B2",100,0),cell("READ",100,200)])]
 cfg=dict(stage="E12",frozen_utc=datetime.now(timezone.utc).isoformat(),target_chain_id=2026111504,rpc="http://127.0.0.1:39545",service_rpc="http://127.0.0.1:39546",block_target_s=2,block_gas_limit=30000000,formal=schedule,pilot=pilot,pilot_warm=10,pilot_measure="max(30,c): c=10=>30; c=50=>50; c=100=>100",formal_warm=100,formal_measure=1000,timeout_seconds=90,poll_ms=200,tx_gas_limit=2_200_000,gas_price_wei=1_000_000_000,client="Windows Go amd64. One native EIP155 signer, ordered raw sends; no remote signing, no alternate targets. Common HTTP/1.1 transport on validator 1; max 128 TCP connections/host, idle 128; receipt batch max 100. Service on validator 2, transport max 8, 8 workers, receipt-confirmation endpoint releases common slots; B2 symmetric auxiliary empty-record query excluded.",outcomes="receipt_success / receipt_revert / timeout / send_error / rpc_error / application_error separated, intrinsic admission errors retained. ID unique and all 32 nonzero bytes for tx/arm/phase/round/cell/index; READ has logical ID only.",latency="QPC ns relative to unit process origin. Transaction end=first observed successful/failed receipt or presented rejection/deadline; READ end=RPC return decoded and semantic output validated. Throughput = successful count / (last common end - earliest admitted start). Nearest-rank ceil(.95*n) over successful logical rows.",preflight_gates="independent network/fixture identity, canonical fixed block on both validators, actual code and new signer nonce before pilot, factor outputs and B2 dispatcher/empty state; all pilot configurations on dedicated round0; peak actual accepted-unobserved >= c for dedicated transaction c100 pilots or investigate, native read transports exposed. No deliberately overloaded input/no failure removal. OS cache not forced cold; warmups use disjoint IDs; all receipt and verification queues drained before measurements.",service_boundary="B0 receipt event, then read persisted record from validator2 at same receipt block; B2 auxiliary lookup on corresponding B0 matcher for same B2 signer plus B2 ID returns absent, same supplemental RPC/worker queue excluded from common slots. Auxiliary calls never count as B2 throughput. No work from independent auditors during the measured window.",resumption="per-request uncompressed append-only QPC transitions and terminal records. A mid-round process interruption is not silently resampled; preserve partial rows and reconcile accepted/late receipts before any replacement with a clean explicit new coordinate.")
 save(out,cfg);return cfg
if __name__=="__main__":print(freeze()['frozen_utc'])

