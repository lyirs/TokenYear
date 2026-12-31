"""Bundle the offline app. Default build uses only the public example."""
import argparse
import csv
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def bundle(preset=None):
    html = (ROOT / 'index.html').read_text('utf-8')
    css = (ROOT / 'assets/style.css').read_text('utf-8')
    html = html.replace('<link rel="stylesheet" href="assets/style.css">', '<style>\n'+css+'\n</style>')
    for stem in ('core', 'poster', 'app'):
        filename = 'assets/'+stem+'.js'
        js = (ROOT / filename).read_text('utf-8')
        if stem == 'app' and preset:
            # Treat imported strings as data, even when they contain literal HTML.
            data = json.dumps(preset, ensure_ascii=True).replace('<', r'\u003c').replace('>', r'\u003e')
            js = js.replace('const preset=null;', 'const preset='+data+';')
        if '</script' in js.lower():
            raise ValueError('Inline script contains a closing tag')
        html = html.replace('<script src="'+filename+'"></script>', '<script>\n'+js+'\n</script>')
    if 'src="assets/' in html or 'href="assets/' in html:
        raise ValueError("Some assets were not inlined")
    return html


def personal_data(path, year, last):
    if not year or not 2000 <= year <= 9999:
        raise ValueError("Specify --year with a two-column model summary.")
    with path.open(encoding='utf-8-sig',newline='') as f:
        rows = list(csv.reader(f))
    header = [column.strip().casefold() for column in rows[0]] if rows else []
    if (header not in (['model', 'tokens'], ['模型', 'tokens']) or len(rows)<2 or
            not all(len(row)==2 and re.fullmatch(r'[\w./:-]+',row[0]) and
                    re.fullmatch(r'[0-9]+',row[1]) for row in rows[1:])):
        raise ValueError("Use a two-column model,tokens CSV with integer totals.")
    rows[0] = ['model', 'tokens']
    return {"title":f"{year} annual summary", "year":year, "last":last,
            "csv":'\n'.join(','.join(row) for row in rows)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('-o','--output',type=Path)
    parser.add_argument('--personal',type=Path,help='Optional private two-column CSV. Do not publish this output.')
    parser.add_argument('--year',type=int)
    parser.add_argument('--last',help='Last model to display')
    args=parser.parse_args()
    dest=args.output or ROOT/'dist'/'TokenYear.html'
    preset=None
    if args.personal:
        if not args.output or dest.resolve().is_relative_to(ROOT):
            parser.error('Write private reports outside the source tree with -o.')
        preset=personal_data(args.personal,args.year,args.last)
    if dest.suffix.lower()!='.html' or dest.resolve()==ROOT/'index.html':
        parser.error('Choose an output .html file distinct from index.html.')
    page=bundle(preset)
    dest.parent.mkdir(parents=True,exist_ok=True)
    with dest.open('x',encoding='utf-8',newline='\n') as f:
        f.write(page)
    print("Created",dest)


if __name__ == '__main__':
    main()
