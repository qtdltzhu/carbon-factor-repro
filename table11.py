from collections import defaultdict
from statistics import median
import csv,json
from pathlib import Path
lab=Path(__file__).resolve().parent/'data'
def read_rows(file):
 with file.open(encoding='utf8') as f:
  return list(csv.DictReader(f))
data=read_rows(lab/'queries.csv')
assert len(data)==1920
groups=defaultdict(dict)
orders=['C0','D0','F0','C1']
for x in data:
 k=(int(x['L']),x['mix'],x['cutoff'],x['query'],x['sample'],int(x['rep']))
 assert x['side'] not in groups[k]
 groups[k][x['side']]=x
 assert int(x['total_bytes'])==int(x['witness_bytes'])+int(x['output_bytes'])+12
 assert int(x['wire_verify_ns'])>=int(x['verify_ns'])>0
 assert int(x['response_build_ns'])>=int(x['prove_ns'])>0
assert len(groups)==480
for k,group in groups.items():
 assert set(group)==set(orders)
 for name in ['output_sha256','output_bytes','cid_hex','position','version']:
  assert len({x[name] for x in group.values()})==1
 for name in ['root','witness_sha256','witness_bytes']:
  assert len({group[s][name] for s in orders[:3]})==1
 assert len(group['F0']['witness_sha256'])==64
results=[]
for l,m,c,t in sorted({k[:4] for k in groups}):
 samples=[groups[l,m,c,t,'measured',rep] for rep in range(1,11)]
 item=dict(L=l,mix=m,cutoff=c,query=t)
 for metric in ['prove_ns','response_build_ns','verify_ns','wire_verify_ns','witness_bytes']:
  item[metric]={s:median(int(row[s][metric]) for row in samples) for s in orders}
 p=item['prove_ns']
 item['reduction_pct']=100*(1-p['F0']/p['C0'])
 item['ratio_to_dmt']=p['F0']/p['C1']
 item['faster_pairs']=sum(int(row['F0']['prove_ns'])<int(row['C0']['prove_ns']) for row in samples)
 results.append(item)
assert len(results)==24
(lab.parent/'medians.json').write_text(json.dumps(results,indent=2),encoding='utf8')
