"""Start only loopback validators. Always request shutdown of our own four JVMs."""
import argparse
from run_gas import W,P,N,C,D,net,hooks,shutdown,deploy,launch,load,save
from check import gas,bounds,crosscheck
from check_load import audit_load
def main():
    ap=argparse.ArgumentParser()
    ap.add_argument('stage',choices=['smoke','gas','load'])
    stage=ap.parse_args().stage
    if not load(W/'ready.json')['complete']:raise RuntimeError('preparation incomplete')
    tag={'smoke':'smoke','gas':'gas01','load':'load01'}[stage]
    mode='rehearsal' if stage=='smoke' else 'formal'
    owned=N/(mode+'-'+tag)/'owned.json'
    if owned.parent.exists():raise FileExistsError('attempt already exists; preserve its data')
    try:
        if stage=='smoke':
            hooks(net,tag)
            deploy(mode,tag,[])
        elif stage=='gas':
            launch()
            crosscheck(38547,gas()+bounds(),'gas')
        else:
            from run_load import setup_chain,fixtures,measure
            setup_chain()
            fixtures()
            measure()
            audit_load()
    finally:
        if owned.exists():shutdown(tag,owned)
if __name__=='__main__':main()

