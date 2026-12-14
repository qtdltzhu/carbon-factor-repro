from prepare import *
env()

sys.path.insert(0,str(B/'network'))
import network as net
def deploy(mode,attempt,paths):
 net.prepare(mode,attempt,paths)
 net.start(mode,attempt)
 net.health(mode,attempt)
 h=load(net.PUB/mode/attempt/'health-public.json')
 assert len(set(v['state_root'] for v in h['nodes']))==1
 save(W/(attempt+'-status.json'),dict(phase=attempt,mode=mode,status='verified',chain=net.enclaves(mode)[0],head=h['common_height'],genesis=h['genesis_hash'],peers=[row['peers'] for row in h['nodes']],period=h['median_block_period_seconds'],release=load(W/'02_发行文件验证.json')['observed_sha256'],command='python besu/experiment.py '+attempt,issues=[],next='launch formal tests'))
 return h
