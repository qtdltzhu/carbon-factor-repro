from prepare import *
env()
f=F/'fixtures';d=D/'夹具'
if not (d/'fixtures-draft.json').exists():run(sys.executable,'-B',f/'inputs.py')
go(P/'fixtures.exe',f)
shutil.copyfile(d/'build/CarbonMatcherV2.abi', F/'runner/matcher.abi.json')
go(D/'采集/runner-amd64.exe',F/'runner')
if not (d/'fixtures-public.json').exists():run(P/'fixtures.exe','prepare')
run(sys.executable,'-B',F/'runner/schedule.py')
