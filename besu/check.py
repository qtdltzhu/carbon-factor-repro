import csv
from prepare import *
from collections import Counter,defaultdict
import gzip,statistics as stat
from urllib.request import build_opener,ProxyHandler,Request
from statistics import median as med
base=ROOT/'data'
out=W/'comparison';out.mkdir(exist_ok=True)
def rows(f):
 with f.open(encoding='utf-8-sig',newline='') as h:return list(csv.DictReader(h))
def lines(f):
 with (gzip.open if f.suffix=='.gz' else open)(f,'rt',encoding='utf8') as h:yield from map(json.loads,h)
def table(name,rr):
 with (out/name).open('w',encoding='utf-8-sig',newline='') as f:
  c=csv.DictWriter(f,fieldnames=list(rr[0]));c.writeheader();c.writerows(rr)
def splitmed(rs,key='gas_used',count=10):
 groups=[[int(r[key]) for r in rs if int(r['round'])==i] for i in range(1,6)]
 assert all(len(g)==count for g in groups)
 return med(med(g) for g in groups)
def summary(g,p):
 a=splitmed([x for x in g if x['stage']=='E10'])
 b=splitmed(p)
 return dict(atomic=a,locked=b,saving_pct=100*(1-a/b),threshold_difference=splitmed(p,'vote_gas')-a,close=splitmed(p,'close_gas'),first=splitmed([x for x in g if x['stage']=='E10-first'],count=1))
def curves(g):
 result={}
 depths=[1,4,8,16,32,64,128,200]
 for n in ['P1','P3A','P3B']:
  result[n]=[]
  for d in depths:
   path=('P1-shallow' if n=='P1' else 'P3-shallow') if d==1 else n+'-deep'
   r=[x for x in g if x['path']==path and int(x['L'])==(200 if d==1 else d)]
   assert all(int(x['depth'])==d for x in r)
   result[n].append(splitmed(r))
 result['length_latest']={l:splitmed([r for r in g if r['path']=='P1-shallow' and int(r['L'])==l]) for l in depths[1:]}
 result.update(depths=depths,slope=stat.linear_regression(depths,result['P1']).slope,d16_increase=100*(result['P1'][3]/result['P1'][0]-1),depth200_diff=result['P3B'][-1]-result['P3A'][-1])
 return result
def gas():
 d=C/'B0';e=C/'对照'
 original=rows(base/'gas.csv');pairs=rows(base/'paired.csv')
 obs=rows(d/'live/transactions.csv')
 assert len(obs)==2045 and len(set(x['tx_hash'] for x in obs))==2045 and all(x['verified']=='true' for x in obs)
 g=[x for x in obs if x['stage']=='E11' or x['stage'] in ('E10','E10-first') and x['method']=='vote3']
 assert len(g)==1805 and all(x['status']=='1' for x in g)
 def key(x):return tuple(x[k] for k in ['stage','path','L','round','sample','method','version'])
 ref={key(x):x for x in original}
 assert ref.keys()=={key(x) for x in g}
 for x in g:
  y=ref[key(x)]
  assert all(x[k]==y[k] for k in ['depth','status','expected_version','not_covered','rejected_covered'])
  x.update(original_gas=y['gas_used'],difference=int(x['gas_used'])-int(y['gas_used']))
 table('gas-1805.csv',g)
 locked=rows(e/'transactions.csv')
 assert len(locked)==325 and all(x['receipt_status']=='1' for x in locked)
 checks=list(lines(e/'contract-checks.jsonl.gz'))
 votes={r['tx'] for r in checks if r['event']=='threshold/fail-closed' and r['read_version']==0}
 assert len(votes)==50
 measured=[]
 for pair in pairs:
  k=pair['logical_key']
  group={r['path']:r for r in locked if r['logical_key']==k}
  v=group['threshold_vote'];c=group['close']
  assert v['tx_hash'] in votes
  total=int(v['gas_used'])+int(c['gas_used'])
  measured.append(dict(round=pair['round'],version=pair['version'],logical_key=k,vote_gas=v['gas_used'],close_gas=c['gas_used'],gas_used=total,original=pair['gas_used'],difference=total-int(pair['gas_used']),block_gap=int(c['block_number'])-int(v['block_number']),vote_tx=v['tx_hash'],close_tx=c['tx_hash']))
 table('locked-50.csv',measured)
 result=dict(original=summary(original,pairs),observed=summary(g,measured),zero_reads=len(votes),block_gap=Counter(x['block_gap'] for x in measured),main_rows=len(obs),locked_rows=len(locked),main_changed=sum(x['difference']!=0 for x in g),locked_changed=sum(x['difference']!=0 for x in measured),curves=dict(original=curves(original),observed=curves(g)))
 save(out/'gas.json',result)
 print('gas',result['observed'],result['main_changed'],result['locked_changed'])
 return obs+locked
def bounds():
 result=[];rec=[]
 for name in ['P1','P3A-low','P3A-high','P3B-low','P3B-high']:
  folder=C/'B0/capacity'/name
  local=rows(folder/'transactions.csv')
  rec.extend(local)
  raw=list(lines(folder/'events.jsonl'))
  assert len(local)==len(raw)
  for tx,event in zip(local,raw):
   assert event['tx_hash']==tx['tx_hash'] and event['okay']
   depth=int(tx['depth']) if tx['stage']=='capacity-match' else 0
   old,=[x for x in rows(base/'bounds.csv') if x['domain']==name and x['op']==tx['method'] and int(x['actual_or_probed_d'])==depth]
   gas=int(tx['gas_used'])
   result.append(dict(domain=name,operation=tx['method'],depth=depth,version=tx['version'],status=tx['status'],original_status=old['receipt_status'],gas=gas,original_gas=old['gas_used'],difference=gas-int(old['gas_used']),oog=event['checks'].get('trace_OOG_observed',False),hash=tx['tx_hash']))
 table('boundary-23.csv',result)
 assert len(result)==23
 save(out/'bounds.json',result)
 print('bounds',[(x['domain'],x['depth'],x['version'],x['gas'],x['oog']) for x in result if x['status']=='0' or x['depth']>0])
 return rec
http=build_opener(ProxyHandler({}))
def batch(port,requests):
 q=[dict(jsonrpc='2.0',id=i,method=method,params=params) for i,(method,params) in enumerate(requests)]
 for t in range(3):
  try:
   with http.open(Request('http://127.0.0.1:'+str(port),data=json.dumps(q).encode(),headers={'Content-Type':'application/json'}),timeout=45) as r:
    data=json.load(r)
   result={x['id']:x['result'] for x in data}
   return [result[i] for i in range(len(q))]
  except Exception:
   if t==2:raise
   time.sleep(1)
def crosscheck(port,rr,name):
 total=0;blocks={}
 for start in range(0,len(rr),60):
  part=rr[start:start+60]
  receipts=batch(port,[('eth_getTransactionReceipt',[x['tx_hash']]) for x in part])
  for x,r in zip(part,receipts):
   assert r['transactionHash']==x['tx_hash'] and int(r['blockNumber'],16)==int(x['block_number']) and int(r['gasUsed'],16)==int(x['gas_used'])
   assert int(r['status'],16)==(1 if x.get('status')=='receipt_success' else int(x.get('status',x.get('receipt_status'))))
   assert r['blockHash']==blocks.setdefault(r['blockNumber'],r['blockHash'])
   if 'block_hash' in x:assert r['blockHash']==x['block_hash']
   total+=1
 headers=[]
 nums=sorted(blocks,key=lambda b:int(b,16))
 for start in range(0,len(nums),50):
  for h in batch(port,[('eth_getBlockByNumber',[n,False]) for n in nums[start:start+50]]):
   assert h['hash']==blocks[h['number']] and int(h['gasLimit'],16)==30000000
   headers.append(dict(height=int(h['number'],16),hash=h['hash'],timestamp=int(h['timestamp'],16),tx=len(h['transactions']),gas=int(h['gasUsed'],16)))
 table(name+'-blocks.csv',headers)
 result=dict(tx=total,unique=len({x['tx_hash'] for x in rr}),blocks=len(blocks),port=port,hashes_verified=True,gas_limit=30000000)
 assert total==result['unique']
 save(out/(name+'-cross.json'),result);print(result,flush=True)
if __name__=='__main__':
 alltx=gas()+bounds()
 crosscheck(38547,alltx,'gas')

