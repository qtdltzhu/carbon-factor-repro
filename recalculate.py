"""Run with Python 3.10+ from any directory. All inputs are local."""
from collections import defaultdict, Counter
from pathlib import Path
from statistics import median, linear_regression
import csv
import json
import runpy
from decimal import Decimal, ROUND_HALF_UP

if not __debug__:
    raise SystemExit("Run without -O to enable checks")

root = Path(__file__).resolve().parent
def records(name):
    with (root / 'data' / name).open(encoding='utf-8-sig') as file:
        return list(csv.DictReader(file))

def round_median(rows, field):
    samples = defaultdict(list)
    for row in rows:
        samples[row['round']].append(int(row[field]))
    assert len(samples) == 5
    return median(median(values) for values in samples.values())

observed = {'7.R0':[], '7.R3':[]}
for row in records('replacement.csv'):
    pairs = [('conflicts','states'),('ambiguous','valid_queries'),('errors','paired_queries')]
    n = int(row['rounds'])
    assert all(int(row[k])%n==0 for pair in pairs for k in pair)
    observed['6.'+row['path']+'.'+row['group']]=[f"{int(row[a])//n}/{int(row[b])//n}" for a,b in pairs]
    print('Table 6',row['group'],row['path'],*[f"{int(row[a])//n}/{int(row[b])//n}" for a,b in pairs])

states = json.loads((root/'data/states.json').read_text(encoding='utf8'))
queries = records('match.csv')
assert len(queries)==len({(x['trace'],x['id']) for x in queries})==15641
errors = defaultdict(Counter)
for x in queries:
    state = states['/'.join(x[k] for k in ('trace','step','cid'))]
    assert int(state['T']) == int(x['T'])
    t = int(x['t'])
    versions = {v['n']:v for v in state['vs'] if v['event_time'] and v['event_time']==v['approved_at']}
    covered = {n for n,v in versions.items() if v['s']<=t and (not v['e'] or t<v['e'])}
    assert len(covered)<=1
    allowed = {n for n,v in versions.items() if not state['disabled'] and n>=state['floor']
               and (v['state']==4 or (v['state']==6 and not v['secure']))
               and (int(x['role']) in (1,3) or str(v['owner']) in (x['org'],'0'))}
    expected = max(covered & allowed,default=0)
    assert expected==int(x['truth_v'])==int(x['R0_v'])
    prior = [n for n,v in versions.items() if v['event_time']<=t]
    recent = max(prior,key=lambda n:(versions[n]['event_time'],n),default=0)
    older = [n for n in allowed if covered and n<max(covered) and versions[n]['s']<=t]
    picks = dict(R0=int(x['R0_v']),R1=max(allowed,default=0),R2=recent if recent in allowed else 0,
                 R3=expected or max(older,default=0),R3prime=max((n for n in allowed if n in covered),default=0))
    for rule,version in picks.items():
        assert version==int(x[rule+'_v'])
        outcome = 'match' if version==expected else 'false_accept' if not expected else 'wrong' if version else 'false_reject'
        errors[rule][outcome]+=1
    if x['trace']=='P4' and x['caller']=='U' and x['t']=='1815652800' and int(x['block']) in (26,28,29,30,31):
        observed['7.R0'].append(expected)
        observed['7.R3'].append(picks['R3'])
        print('Table 7 block, R0, R3',x['block'],expected,picks['R3'])
for rule,c in errors.items():
    observed['8.'+rule]=[c[k] for k in ('match','wrong','false_accept')]
    assert c['false_reject']==0
    print('Table 8',rule,*[c[k] for k in ('match','wrong','false_accept','false_reject')])
assert all(x['value_equal']=='1' for x in queries)
print('Recorded value equality flags (values withheld)',sum(int(x['value_equal']) for x in queries))
print('R3prime extra visits',sum(int(x['extra_visits']) for x in queries))

observations = records('roots.csv')
for side in ['I0','I1']:
    for pos in range(7,10):
        row = [x for x in observations if x['Impl']==side and int(x['RequestedPosition'])==pos]
        assert len(row)==12
        observed[f'9.{side}.{pos}']=[]
        for q in range(7,10):
            group=[x for x in row if int(x['WitnessPosition'])==q]
            observed[f'9.{side}.{pos}'].append(f"{sum(x['Accepted']=='True' for x in group)}/{len(group)}")
        print('Table 9',side,pos,*[sum(x['Accepted']=='True' and int(x['WitnessPosition'])==q for x in row) for q in range(7,10)])
for side in ['I0','I1','I3']:
    rows = [x for x in records('retention.csv') if x['side']==side]
    assert len(rows)==21 and all(x['mutations']==x['rejected'] for x in rows)
    observed['10.'+side]=[sum(int(x[k]) for x in rows) for k in ('earlier','final','valid','rejected')]
    print('Table 10',side,*[sum(int(x[k]) for x in rows) for k in ('earlier','final','valid','rejected')])

print('State-only updates by digest changes',Counter(x['changed_digest_k'] for x in records('digest.csv') if x['kind'] in ('verify','reject')))
ratios = [100*int(x['hash_ns'])/int(x['total_ns']) for x in records('phases.csv')
          if (x['L'],x['path'],x['implementation'],x['sync'],x['scope'])==('200','P3','I0','FULL','reject')]
assert len(ratios)==10
print('Hash share %',median(ratios))
for key in [('L200-P3','reject','0'),('L200-P1','mechanism','1')]:
    rows = [x for x in records('ablation.csv') if (x['cell'],x['kind'],x['index'])==key]
    assert len(rows)==10
    print('Ablation',key,*[median(float(x[k]) for x in rows) for k in ('I0_new_objects','I0_new_blob','I2_new_objects','I2_new_blob')])
for days in [5,2,1]:
    print('Scenario days/month, requests/s',days,round(5_000_000/(12*days*8*3600),2))
publish = defaultdict(list)
for x in records('storage.csv'):
    if x['metric']=='target_publish_ms':
        publish[x['L'],x['mix']].append(float(x['I0'])-float(x['I1']))
for key,delta in publish.items():
    assert len(delta)==10
    print('Fig 3 publication delta ms',key,min(delta),median(delta),max(delta))


gas = records('gas.csv')
pairs = records('paired.csv')
votes = [r for r in gas if r['stage'] == 'E10']
assert len(pairs) == len(votes) == 50
assert {(r['round'], r['version']) for r in pairs} == {(r['round'], r['version']) for r in votes}
assert {r['tx'] for r in records('locks.csv') if r['read_version'] == '0'} == {r['vote_tx'] for r in pairs}
base = round_median(votes, 'gas_used')
control = round_median(pairs, 'gas_used')
print('Replacement: atomic, locked, saving %, vote difference, close, first approval')
print(base, control, 100 * (1-base/control), round_median(pairs,'vote_gas')-base,
      round_median(pairs,'close_gas'),round_median([r for r in gas if r['stage']=='E10-first'],'gas_used'))

depths = [1,4,8,16,32,64,128,200]
curves = {}
for name in ['P1','P3A','P3B']:
    curve = []
    for d in depths:
        path = ('P1-shallow' if name=='P1' else 'P3-shallow') if d==1 else name+'-deep'
        subset = [r for r in gas if r['path']==path and int(r['L'])==(200 if d==1 else d)]
        assert len(subset)==50 and all(int(r['depth'])==d and r['status']=='1' for r in subset)
        curve.append(round_median(subset,'gas_used'))
    curves[name] = curve
    print(name,curve)
print('P1 slope, d16 increase %, P3B-P3A at 200',linear_regression(depths,curves['P1']).slope,
      100*(curves['P1'][3]/curves['P1'][0]-1),curves['P3B'][-1]-curves['P3A'][-1])
bounds = records('bounds.csv')
for name in curves:
    reached = max(int(r['actual_or_probed_d']) for r in bounds if r['path']==name and r['receipt_status']=='1')
    failed = [int(r['candidate_version']) for r in bounds if r['path']==name and r['confirmed_OOG']=='True' and r['op']=='vote3']
    observed['bound.'+name]=[reached,*failed]
    print(name,'deepest success, failed approval', reached,failed)

requests = records('requests.csv')
assert len(requests)==len({row['tx_hash'] for row in requests})==30000
loads = defaultdict(list)
for row in requests:
    loads[int(row['d']),int(row['c']),int(row['round'])].append(row)
for depth in [1,200]:
    for cap in [10,50,100]:
        rates, delays = [], []
        for turn in range(1,6):
            rows=loads[depth,cap,turn]
            assert len(rows)==1000 and all(row['status']=='receipt_success' for row in rows)
            seconds=(max(int(row['receipt_ns']) for row in rows)-min(int(row['start_ns']) for row in rows))/1e9
            rates.append(len(rows)/seconds)
            delays.append(sorted(int(row['receipt_ns'])-int(row['start_ns']) for row in rows)[949]/1e9)
        observed[f'12.{depth}.{cap}']=[f'{median(v):.2f}' for v in (rates,delays)]
        print('Table 12 depth, concurrency, TPS, P95 (s)',depth,cap,median(rates),median(delays))
# Section 3.5. Ref. [32], p. 49 reports reviewed records, not transaction counts.
reviewed_records = 5_000_000
working_seconds = 248 * 8 * 3600
mean_review_rate = reviewed_records / working_seconds
print(f'Average reviewed records per working second: {mean_review_rate:.2f}')
# Scenario: one accounting request per reviewed record, same work schedule.
print(f'Average requests/s (baseline, double): {mean_review_rate:.2f}, {2 * mean_review_rate:.2f}')

storage = defaultdict(list)
for r in records('storage.csv'):
    if r['metric']=='final_bytes':
        storage[r['L'],r['mix']].append(r)
assert len(storage)==21 and all(len(v)==10 for v in storage.values())
savings = [100*(1-median(int(r['I0']) for r in rows)/median(int(r['I1']) for r in rows)) for rows in storage.values()]
print('Storage savings %',min(savings),max(savings))
runpy.run_path(str(root/'table11.py'))
summary = json.loads((root/'medians.json').read_text(encoding='utf8'))
for x in summary:
    if x['mix']=='P3' and x['cutoff']=='post':
        print('Table 11',x['L'],x['query'], 'VC-MT / DMT')
        for k in ['witness_bytes','prove_ns','verify_ns','wire_verify_ns']:
            print(k, x[k]['F0'], x[k]['C1'])
        print('Three VC-MT generation times (ns)',*[x['prove_ns'][s] for s in ['C0','D0','F0']])

for task in ['last','history']:
    for field in ['witness_bytes','prove_ns','verify_ns','wire_verify_ns']:
        ratios = [row[field]['F0']/row[field]['C1'] for row in summary if row['query']==task]
        assert len(ratios)==12
        print(task,field,'VC lower:',sum(value<1 for value in ratios),'reduction percent:',round(100*(1-max(ratios)),2),round(100*(1-min(ratios)),2))
# Compare only original measurements to the published values. Fresh timings are independent.
def display(number, digits):
    return str(Decimal(str(number)).quantize(Decimal(1).scaleb(-digits),rounding=ROUND_HALF_UP))

for row in summary:
    if row['mix']!='P3' or row['cutoff']!='post':
        continue
    key=f"11.{row['L']}.{row['query']}"
    observed[key]=[]
    for metric,digits in [('witness_bytes',0),('prove_ns',2),('verify_ns',3),('wire_verify_ns',3)]:
        unit=1000000 if digits else 1
        observed[key].append('/'.join(display(row[metric][side]/unit,digits) for side in ('F0','C1')))
    if row['L']==200 and row['query']=='history':
        observed['reply.history200']=[display(100*(1-row[k]['F0']/row[k]['C1']),2)
                                      for k in ('witness_bytes','verify_ns','wire_verify_ns')]
observed['scenarios']=[display(reviewed_records/(days*8*3600),2) for days in (248,124,60,24,12)]
observed['Fig3.savings']=[display(x,2) for x in (min(savings),max(savings))]
observed['Fig4.P1']=[display(linear_regression(depths,curves['P1']).slope,0),
                     display(100*(curves['P1'][3]/curves['P1'][0]-1),1),
                     display(curves['P3B'][-1]-curves['P3A'][-1],0)]
observed['replacement']=[display(x,2) for x in (base/10000,control/10000,100*(1-base/control))]
figure3=[]
for (length,mix),rows in storage.items():
    vc,dmt=[median(int(x[k]) for x in rows) for k in ('I0','I1')]
    delta=publish[length,mix]
    figure3.append(dict(L=int(length),mix=mix,vc_bytes=vc,dmt_bytes=dmt,saving_pct=100*(1-vc/dmt),
                        min_ms=min(delta),median_ms=median(delta),max_ms=max(delta)))
targets=json.loads((root/'data/paper_targets.json').read_text(encoding='utf8'))
checks={name:dict(expected=targets.get(name),actual=observed.get(name),passed=targets.get(name)==observed.get(name))
        for name in sorted(targets.keys()|observed.keys())}
failed=[k for k,item in checks.items() if not item['passed']]
report=dict(checks=checks,failed=failed,figure3=figure3,figure4=dict(depth=depths,gas=curves))
(root/'comparison.json').write_text(json.dumps(report,indent=2),encoding='utf8')
if failed:
    raise SystemExit('Mismatch: '+', '.join(failed))
print('PASS:',len(checks),'comparison groups. See comparison.json')

