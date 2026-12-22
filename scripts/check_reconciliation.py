import json
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile


def run(home, *args):
    p = subprocess.run([sys.argv[1], '--json', *args], env={'HOME':str(home),'PATH':os.environ['PATH']}, capture_output=True, text=True, check=True)
    return json.loads(p.stdout)['result']


def coverage(home):
    return next(x['local'] for x in run(home,'status','--coverage')['providers'] if x['source']=='export-file')


with tempfile.TemporaryDirectory() as d:
    root=Path(d)
    home=root/'home'
    home.mkdir()
    run(home,'init')
    a=root/'a'
    b=root/'b'
    a.mkdir()
    b.mkdir()
    (a/'one.txt').write_text('Synthetic one')
    (a/'two.txt').write_text('Synthetic two')
    (b/'one.txt').write_text('Synthetic one')
    for directory in (a,a,b,b):
        run(home,'sync','--source','export-file','--source-dir',str(directory))
    report=coverage(home)
    assert report['reconciliation']['state']=='complete'
    assert report['reconciliation']['observed_records']==1
    assert report['reconciliation']['retained_records']==1
    snap=run(home,'backup')
    fresh=root/'fresh'
    fresh.mkdir()
    run(fresh,'restore','--repo',snap['repo'],'--key',snap['key'])
    assert coverage(fresh)['reconciliation']==report['reconciliation']
    db,=home.rglob('exportcrawl.db')
    with sqlite3.connect(db) as conn:
        conn.execute('delete from last_capture_ids')
    with sqlite3.connect(db) as conn:
        conn.execute('pragma wal_checkpoint(truncate)')
    assert coverage(home)['reconciliation']['state']=='unknown'
    result = subprocess.run([sys.argv[1], "--json", "backup"],
                            env={"HOME":str(home), "PATH":os.environ["PATH"]},
                            text=True, capture_output=True, timeout=30)
    assert result.returncode != 0 and not json.loads(result.stdout)["ok"]
    assert run(home,"backup","list")==[snap["snapshot"]]
print('Reconciliation repeat, reduced scope, corruption and restore passed')
