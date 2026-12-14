from prepare import *
import concurrent.futures
env()
def seed(fl):
 with (W/('seed-'+fl+'.log')).open('xb') as log:
  run(P/'gas.exe','--mode',fl if fl=='seed' else 'front:'+fl,stdout=log,stderr=log,env=dict(os.environ,GOMAXPROCS='1',B0_FRONT_FINE='0' if fl in ['seed','P1'] else '1'))
 print('done',fl,flush=True)
with concurrent.futures.ThreadPoolExecutor(max_workers=5) as pool:list(pool.map(seed,['P1','seed','P3A-low','P3B-low','P3A-high','P3B-high']))
