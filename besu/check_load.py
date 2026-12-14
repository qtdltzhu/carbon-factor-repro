from check import *
def stats(a):return dict(min=min(a),median=med(a),max=max(a))
def aggregate(records):
 groups=defaultdict(list)
 for r in records:groups[int(r['d']),int(r['c']),int(r['round'])].append(r)
 summary=[]
 for (depth,cap,rep),batch0 in sorted(groups.items()):
  assert len(batch0)==1000 and len(set(int(x['index']) for x in batch0))==1000
  good=[x for x in batch0 if x['status']=='receipt_success']
  assert len(good)==1000
  delta=(max(int(x['receipt_ns']) for x in batch0)-min(int(x['start_ns']) for x in batch0))/1e9
  p95=sorted(int(x['receipt_ns'])-int(x['start_ns']) for x in batch0)[949]/1e9
  summary.append(dict(d=depth,c=cap,round=rep,n=len(good),window_s=delta,tps=len(good)/delta,p95_s=p95,gas=med(int(x['gas_used']) for x in good)))
 return summary
def audit_load(check_chain=True):
 formal=[];allrows=[];pilot=warm=0;counts=Counter()
 for f in sorted((D/'采集').glob('*/r*/B0-*/cell-status.json')):
  s=load(f)
  assert s['status']=='complete'
  for phase in ('warm','measured'):
   path=f.parent/phase
   q=list(lines(path/'requests.jsonl'))
   receipts={v['uid']:v for v in lines(path/'receipts.jsonl')}
   assert len(receipts)==len(q)==s[phase]['successful']==s[phase]['planned']
   assert all(x['arm']=='B0' and x['phase']==phase for x in q)
   for r in q:
    tx=receipts[r['uid']]
    rc=tx['receipt']
    assert r['tx_hash']==rc['transactionHash'] and int(rc['status'],16)==1 and r['status']=='receipt_success'
    assert r['block_hash']==rc['blockHash'] and int(rc['gasUsed'],16)==r['gas_used']
    assert r['receipt_ns']==tx['receipt_observed_ns']==r['common_end_ns'] and r['receipt_ns']>r['start_ns']
    assert len(rc['logs'])==1 and r['service_ok'] and r['broadcast_accepted']
    assert r['matched_version']==(200 if r['d']==1 else 1),r['matched_version']
    counts[r['d'],r['gas_used']]+=1
   allrows.extend(q)
   if q[0]['cell_phase']=='pilot':pilot+=len(q)
   elif phase=='warm':warm+=len(q)
   else:formal.extend(q)
 assert len({x['tx_hash'] for x in allrows})==len(allrows) and len({x['id'] for x in allrows})==len(allrows)
 assert len(formal)==30000 and warm==3000
 keys='round c d index start_ns receipt_ns status gas_used block_number block_hash tx_hash'.split()
 table('requests-30000.csv',[{k:r[k] for k in keys} for r in formal])
 a=aggregate(rows(base/'requests.csv'));b=aggregate(formal)
 assert len(a)==len(b)==30
 table('load-30.csv',b)
 result=[]
 for d in [1,200]:
  for c in [10,50,100]:
   item=dict(depth=d,cap=c)
   for field in ['tps','p95_s','gas']:
    for label,rs in [('old',a),('new',b)]:
     vals=[x[field] for x in rs if (x['d'],x['c'])==(d,c)]
     assert len(vals)==5
     for k,v in stats(vals).items():item[label+'_'+field+'_'+k]=v
    item[field+'_pct']=100*(item['new_'+field+'_median']/item['old_'+field+'_median']-1)
   result.append(item)
 table('table12.csv',result)
 status=dict(formal=len(formal),warm=warm,pilot=pilot,unique=len(allrows),verified_counts={str(k):v for k,v in counts.items()},cells=result)
 save(out/'load.json',status)
 print('formal',len(formal),'warm',warm,'pilot',pilot)
 for x in result: print(x['depth'],x['cap'],x['new_tps_median'],x['new_p95_s_median'],x['new_gas_median'])
 if check_chain:crosscheck(39547,allrows,'load')
if __name__=='__main__':audit_load()

