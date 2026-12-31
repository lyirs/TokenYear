'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const C = require('../assets/core.js');
const report = (sources,year='2026',options={})=>C.rank(C.reconcile(sources,year).raw,options);
const csv = text=>C.fromCSV(text,'2026');
const json = obj=>C.fromJSON(JSON.stringify(obj),'2026');

test('the public example has a stable total and cutoff',()=>{
  const text=fs.readFileSync(path.join(__dirname,'../examples/models.csv'),'utf-8');
  const r=report([csv(text)]);
  assert.equal(r.total,15431265273n);
  assert.equal(r.items[9].model,'gemini-2.5-pro');
  assert.equal(r.items.length,13);
  assert.deepEqual(C.headline(r.total,'auto'),['15.43','B']);
  assert.ok(C.toCSV(r.items).startsWith('\uFEFFmodel,tokens\r\n'));
  assert.deepEqual(report([csv(C.toCSV(r.items))]),r);
});

test('compact headings promote rounded units without losing integer precision',()=>{
  for (const [n,value,unit] of [
    [0n,'0',''], [999n,'999',''], [1000n,'1.00','K'], [1005n,'1.01','K'],
    [999994n,'999.99','K'], [999995n,'1.00','M'], [9999999n,'10.00','M'],
    [999994999n,'999.99','M'], [999995000n,'1.00','B'], [999995000000n,'1.00','T'],
    [9007199254741010n,'9,007.20','T']
  ]) assert.deepEqual(C.headline(n),[value,unit]);
  assert.deepEqual(C.headline(9007199254741010n,'full'),['9,007,199,254,741,010','']);
  assert.deepEqual(C.headline(4999999n,'billions'),['4,999,999','']);
  assert.deepEqual(C.headline(5000000n,'billions'),['0.01','B']);
  assert.deepEqual(C.headline(1000000000000n,'billions'),['1,000.00','B']);
});

test('effort and release tags can be merged independently',()=>{
  const a=csv('model,tokens\nGemini-4-Neon-XHigh,123\ngemini-4-neon-medium,23\ngemini-4-neon-high,4\ngpt-4o-2024-08-06,5\ngpt-4o,4');
  assert.deepEqual(report([a]).items,[{model:'gemini-4-neon',tokens:150n},{model:'gpt-4o',tokens:9n}]);
  assert.equal(report([a],2026,{effort:false}).items.length,4);
  assert.equal(report([a],2026,{dates:false}).items.length,3);
  assert.equal(C.canonical('gpt-5.1-codex-max'),'gpt-5.1-codex-max');
  assert.equal(C.canonical('claude-opus-5-5'),'claude-opus-5.5');
  assert.equal(C.canonical('gpt-4o-high-2024-08-06'),'gpt-4o');
  assert.equal(C.family('codex-auto-review'),'gpt');
  assert.equal(C.family('qwen/qwen3.7-max'),'qwen');
});
test('English New API CSV imports ignore refunds and cached subsets',()=>{
  const text=fs.readFileSync(path.join(__dirname,'../examples/new-api.csv'),'utf-8');
  const s=csv(text);
  assert.equal(s.kind,'New API');
  assert.equal(report([s]).total,2250000n);
  assert.equal(report([s]).items.length,2);
});
test('legacy Chinese New API exports count each usage record once',()=>{
  const header='时间,类型,模型,输入 Token,输出 Token,缓存读取,缓存写入,请求 ID,详情\r\n';
  const base='2026-01-02,消耗,gpt-4o,"1,001",10,502,3,rid,"a\nb""c,"\r\n';
  const text=header+base+base+'2026-10-10,退款,gpt-4o,7000,2,0,0,r2,test\r\n2025-01-02,消耗,x,12,23,0,0,r3,test\r\n';
  const a=C.makeSource('file');
  const reader=C.csvReader(a,2026);
  for (const char of text)reader.feed(char);
  reader.feed('',true);
  assert.equal(a.duplicate,1);
  assert.equal(report([a]).total,1011n);
  assert.equal(report([a],2025).total,35n);
  const b=csv(header+base+'2026-02-01,消耗,gpt-4o,21,2,0,0,xyz,test');
  assert.equal(report([a,b]).total,1034n);
  assert.equal(C.reconcile([a,b],'2026').duplicate,1);
  a.enabled=false;
  assert.equal(report([a,b]).total,1034n);
});

test('OpenAI exports, daily breakdowns, API dashboard and collector',()=>{
  const csvData='start_time,model,input_tokens,output_tokens,input_cached_tokens\n1767225600,gpt-4o,71,9,23';
  assert.equal(report([csv(csvData)]).total,80n);
  assert.equal(report(json({data:[{start_time:1767225600,results:[{model:'gpt-4o',input_tokens:71,output_tokens:9}]}]})).total,80n);
  assert.equal(report(json({success:true,data:[{model_name:'x',token_used:13}]})).total,13n);
  const ccusage={daily:[{date:'2026-01-20',totalTokens:111,modelBreakdowns:[{modelName:'x',inputTokens:81,cacheReadTokens:11,cacheCreationTokens:6,outputTokens:13}]}],totals:{totalTokens:111}};
  assert.equal(report(json(ccusage)).total,111n);
  assert.equal(report(json({daily:[{date:'2026-01-20',models:{x:{totalTokens:111}}}]})).total,111n);
  assert.equal(report(json({format:'tokenyear/1',year:2026,sources:[{name:'Codex',rows:[{model:'gpt-4o',date:'2026-02-23',tokens:'50'}]}]})).total,50n);
});
test('aggregates have a fixed year and exclude unresolved models',()=>{
  const s=csv('模型\tTokens\n未识别模型\t40\nUnknown\t50\nUnidentified model\t40\nx\t25');
  assert.equal(s.unknown,3);
  assert.equal(s.kind,'Model summary');
  assert.equal(s.title,'Imported data');
  assert.equal(C.names.other,'Other');
  assert.equal(report([s]).total,25n);
  assert.equal(report([s],2025).total,0n);
});
test('diagnostics and collector notes use English for all input languages',()=>{
  assert.throws(()=>csv('模型,Tokens\nx,-1'),/Row 2 .*Token counts/);
  const [s]=json({format:'tokenyear/1',year:2026,sources:[{name:'Codex',skipped:1,errors:2,rows:[{model:'x',tokens:5}]}]});
  assert.equal(s.kind,'Local collection');
  assert.deepEqual(s.notes,['Skipped 1 invalid or unidentified record.','Could not fully read 2 files.']);
});
test('exact arithmetic survives round-trip above Number.MAX_SAFE_INTEGER',()=>{
  const result=report([csv('model,tokens\nx,9007199254740993\nx,17')]);
  assert.equal(result.total,9007199254741010n);
  assert.deepEqual(result,report([csv(C.toCSV(result.items))]));
});
test('malformed, cost-only, spreadsheet formula and admin exports fail closed',()=>{
  for (const s of [
    'model,price\nx,5','model,tokens\nx,1.3','model,tokens\n=X(),3',
    'model,tokens\nx,"1,33"','model,tokens\nx,"5','model,tokens\nx,1,1',
    '类型,用户,模型,输入,输出\n消耗,someone,x,19,3',
    'model,tokens,date\nx,1,2026-02-31'
  ]) assert.throws(()=>csv(s));
  assert.throws(()=>json({success:false,data:[]}));
  assert.throws(()=>json({data:[{model_name:'x',quota:350}]}));
});
test('streamed file loader preserves UTF-8 across chunks',async()=>{
  const f=new Blob(['model,tokens,details\nx,61,"'+ '€'.repeat(360000)+'"']);
  f.name='data.csv';
  const sources=await C.fromFile(f,'2026');
  assert.equal(report(sources).total,61n);
});
