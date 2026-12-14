from run_gas import *
import importlib.util
TAG='load01'
OUT=D/'采集'
sys.path.insert(0,str(F/'runner'))
from schedule import freeze
from run import exec_one,validate_manifest
def setup_chain():
 net.PUB=D/'网络';net.PAPER=D
 net.enclaves=lambda mode:(2026111504,39545,39303)
 base=net.command
 def command(mode,attempt,i):
  api='ETH,NET,WEB3,ADMIN,QBFT,TXPOOL'+(',DEBUG,TRACE' if i==1 else '')
  return [('--rpc-http-api='+api if s.startswith('--rpc-http-api=') else s) for s in base(mode,attempt,i)]+['--tx-pool=SEQUENCED','--tx-pool-max-size=4096','--tx-pool-limit-by-account-percentage=0.03125','--rpc-http-max-active-connections=256','--rpc-http-max-batch-size=128','--data-storage-format=FOREST']
 net.command=command
 hooks(net,TAG)
 alloc=D/'夹具/alloc-public.json'
 assert load(alloc)['chainId']==2026111504
 h=deploy('formal',TAG,[alloc])
 assert h['genesis_hash']!=load(W/'gas01-status.json')['genesis'] if (W/'gas01-status.json').exists() else True
 for i in range(4):
  text=read(N/f'formal-{TAG}/node{i+1}/stdout.log')
  for key in ('Using SEQUENCED','Data storage: Forest','maxActiveConnections=256','maxBatchSize=128','P2P Discovery: disabled','Shanghai:0'):
   assert key in text,key
 save(D/'网络/identity.json',dict(chain_id=2026111504,**h))
def fixtures():
 os.environ['E12_ACCEPTED_GENESIS_HASH']=load(D/'网络/identity.json')['genesis_hash']
 run(P/'fixtures.exe','deploy')
def measure():
 plan=validate_manifest()
 schedule=[q for q in plan['formal'] if q['arm']=='B0']
 pilot=[q for q in plan['pilot'] if q['arm']=='B0']
 assert len(schedule)==30 and len({(q['round'],q['c'],q['d']) for q in schedule})==30
 save(W/'load-plan.json',dict(pilot=pilot,formal=schedule,excluded=['READ','B2'],rounds=5,warm=100,measure=1000,stage='B0 only; preserve original relative order'))
 seen=0
 for phase,cells in [('pilot',pilot),('formal',schedule)]:
  for i,q in enumerate(cells):
   state=dict(phase=phase,completed=i,planned=len(cells),current=q,formal_verified=seen,utc=net.utc())
   save(W/'load-progress.json',state)
   st=exec_one(q,phase)
   for key in ('warm','measured'):
    x=st[key]
    assert x['successful']==x['planned'] and not x['service_failures'] and x['all_auxiliary_drained'] and x['nonce_drained'] and not x['nonce_ambiguous'],x
   x=st['measured']
   if phase=='pilot' and q['c']==100:assert x['peak_accepted_unobserved']==100
   if phase=='formal':seen+=x['successful']
   print(phase,i+1,q['id'],seen,x['success_per_second'],x['common_p95_ms'],flush=True)
  save(W/(phase+'-validated.json'),dict(phase=phase,completed=len(cells),verified=seen,utc=net.utc(),command='runner-amd64.exe --phase ... --arm B0',next='formal' if phase=='pilot' else 'verify per receipt'))
 save(W/'load-progress.json',dict(phase='complete',formal_verified=seen,utc=net.utc()))
