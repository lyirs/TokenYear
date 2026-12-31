import csv
import json
import io
import unittest
import sys
import subprocess
from collections import Counter
from pathlib import Path
from unittest.mock import patch
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit, parse_qs

from tools import newapi_usage as p

class TestUsage(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory(dir=Path(__file__).parent)
        self.addCleanup(temp.cleanup)
        self.base=Path(temp.name)
        self.cn=self.base/"logs.csv"
        self.en=self.base/"logs_2.csv"
        self.sample=self.base/"dashboard.json"
        self.cn.write_text("时间,类型,令牌,分组,模型,流,输入 Token,输出 Token,缓存读取,缓存写入,费用,耗时,IP,请求 ID,详情\n"
        '2026-01-02,消耗,my_token,grp,alpha,是,"1,000",20,512,50,5,30,192.0.2.5,a,"row\\n2,term"\n'
        '2026-01-03,消耗,my_token,grp,alpha,否,10,5,0,0,0,5,192.0.2.5,b,test\n'
        '2026-01-03,消耗,my_token,grp,beta,否,1,1,0,0,3,7,192.0.2.5,c,test\n'
        '2026-01-03,错误,my_token,grp,alpha,否,500,700,0,0,4,0,192.0.2.5,d,test\n'
        '2026-01-03,退款,my_token,grp,alpha,否,500,700,0,0,4,0,192.0.2.5,d,test\n', encoding="utf-8-sig")
        self.en.write_text('Type,Model,Input Tokens,Output Tokens,Cache Read,Request ID\nConsume,alpha,10,5,0,b\nConsume,beta,40,9,10,e\nTop-up,,,,,\n',encoding="utf-8")
        self.sample.write_text(json.dumps({"success":True,"data":[{"model_name":"alpha","token_used":1000,"cache_read_tokens":100,"count":20,"username":"abc"},{"model_name":"alpha","token_used":35,"quota":4},{"model_name":"beta","token_used":2}]}))
    def test_csv_and_json(self):
        self.assertEqual(p.read_files([self.cn]),Counter(alpha=1035,beta=2))
        self.assertEqual(p.read_files([self.cn]),p.read_files([self.sample]))
        self.assertEqual(p.read_files([self.en]),Counter(alpha=15,beta=49))
        self.assertEqual(p.read_files([self.cn,self.en]),Counter(alpha=1035,beta=51))
    def test_csv_failure(self):
        for files in [[self.cn,self.cn],[self.sample,self.cn]]:
            with self.assertRaises(ValueError):p.read_files(files)
        with self.assertRaises(ValueError):p.read_csv(io.StringIO("类型,用户,输入 Token,输出 Token,模型\n消耗,abc,1,2,m"),None)
        with self.assertRaises(ValueError):p.read_csv(io.StringIO("类型,输入 Token,输出 Token,模型\n消耗,x,2,m"),None)
        with self.assertRaises(ValueError):p.read_dashboard({"success":False,"data":[]})
        with self.assertRaises(ValueError):p.read_dashboard({"success":True,"data":[{"quota":100}]})
    def test_cli(self):
        output=self.base/'out.csv'
        done=subprocess.run([sys.executable,'-X','utf8',p.__file__,self.cn,'-o',output],check=True,capture_output=True)
        self.assertIn(b"Saved 1,037 tokens across 2 models",done.stdout)
        self.assertEqual(output.read_text(encoding="utf-8-sig"),"model,tokens\nalpha,1035\nbeta,2\n")
        with self.assertRaises(FileExistsError):p.save(output,Counter(abc=1))
        safe=self.base/'safe.csv'
        p.save(safe,Counter({'=malicious()':14}))
        self.assertIn("'=malicious()",safe.read_text(encoding='utf-8-sig'))
    def test_english_errors(self):
        with self.assertRaisesRegex(ValueError,"Missing column 'Input Tokens'"):
            p.read_csv(io.StringIO("类型,模型,输出 Token\n消耗,alpha,2\n"),None)
        with self.assertRaisesRegex(ValueError,"Missing column 'Model'"):
            p.read_csv(io.StringIO("Type,Output Tokens\nConsume,2\n"),None)
    def test_ranges(self):
        for year,days in [(2024,366),(2026,365)]:
            for size in (1,7,30,31):
                dates=list(p.windows(year,size,1_900_000_000))
                self.assertEqual(sum(b-a+1 for a,b in dates),days*86400)
                self.assertTrue(all(b+1==nexta for (_,b),(nexta,_) in zip(dates, dates[1:])))
                self.assertTrue(all(b-a<86400*size for a,b in dates))
        self.assertEqual(list(p.windows(2026,31,1798153214))[-1][1],1798153214)
    def test_mock_api(self):
        calls=[]
        data=self.sample.read_bytes()
        class Local:
            def open(self,req,timeout=0):
                self_check = urlsplit(req.full_url)
                assert self_check.hostname=="example.invalid" and self_check.path=="/api/data/self"
                assert req.get_header("Authorization")=="Bearer nap_test"
                assert 'nap_test' not in req.full_url
                calls.append({k:int(v[0]) for k,v in parse_qs(self_check.query).items()})
                return io.BytesIO(data)
        with patch.object(p,'build_opener',return_value=Local()),patch.object(p,'getpass',return_value='nap_test'),patch('sys.stdin.isatty',return_value=True):
            self.assertEqual(p.read_site("https://example.invalid",2024,31),Counter(alpha=1035*12,beta=2*12))
        self.assertEqual(len(calls),12)
        self.assertTrue(all(b['start_timestamp']==a['end_timestamp']+1 for a,b in zip(calls,calls[1:])))
    def test_bad_site(self):
        for site in ('http://example.invalid','https://un:pass@example.invalid','https://example.invalid/?access=abc'):
            with self.assertRaises(ValueError):p.read_site(site,2024,31)
        self.assertIsNone(p.NoRedirect().redirect_request(None,None,None,None,None,None))

if __name__=="__main__":unittest.main()
