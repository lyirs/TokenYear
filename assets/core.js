/* TokenYear · DOM-free import, reconciliation and export. */
(function (root) {
  'use strict';
  const colors = {
    gpt: '#68e2b2', gemini: '#98acff', claude: '#ffac80', deepseek: '#65ceff',
    qwen: '#d3a6ff', jev: '#ff98c4', other: '#d3d8e2'
  };
  const names = { gpt:'GPT', gemini:'Gemini', claude:'Claude', deepseek:'DeepSeek',
    qwen:'Qwen', jev:'JEV', other:'Other' };
  const fail = msg => { throw new Error(msg); };
  const number = n => n.toLocaleString('en-US');
  const labelKey = s => String(s ?? '').toLowerCase().replace(/[\s_-]+/g, '');
  const norm = s => String(s ?? '').trim().toLowerCase();

  function integer(v) {
    if (typeof v === 'number' && !Number.isSafeInteger(v))
      fail('Quote large integers in JSON to preserve their exact values.');
    const t = String(v ?? '').trim();
    if (t.length > 36 || !/^(?:\d{1,3}(?:,\d{3})+|\d+)$/.test(t))
      fail('Token counts must be nonnegative integers. In CSV files, quote numbers that contain commas.');
    return BigInt(t.replaceAll(',', ''));
  }

  function canonical(raw, options = {}) {
    let model = norm(raw);
    // Keep distinct model variants such as mini, flash, max and preview.
    // Reasoning and release suffixes can appear in either order.
    for (let pass=0; pass<2; pass++) {
      if (options.effort !== false) {
        model = model.replace(/(?:[-_:\s](?:reasoning[-_])?(?:x[-_]?high|high|medium|low|minimal)|\s*[\[(](?:xhigh|high|medium|low|minimal)[\])])$/i, '');
      }
      if (options.dates !== false) {
        model = model.replace(/-20\d{2}-\d{2}-\d{2}$/, '');
        if (/^(?:anthropic\/)?claude-/.test(model)) model = model.replace(/-20\d{6}$/, '');
      }
    }
    model = model.replace(/^(openai|anthropic|google|deepseek)\/(?=gpt-|codex-|claude-|gemini-|deepseek-)/,'');
    return model.replace(/^(claude-(?:opus|sonnet|haiku|fable)-\d+)-(\d)(?=$|-)/, '$1.$2');
  }
  function family(model) {
    const m = norm(model).split('/').pop();
    if (/^(?:gpt(?:-|$)|codex(?:-|$)|o[134](?:-|$)|text-embedding-)/.test(m)) return 'gpt';
    for (const f of ['gemini','claude','deepseek','qwen','jev']) if (m.startsWith(f)) return f;
    return 'other';
  }
  function display(model) {
    const upper = { gpt:'GPT', deepseek:'DeepSeek', jev:'JEV', xhigh:'XHigh', api:'API', '4o':'4o' };
    return model.replace(/[\p{Letter}\p{Number}.]+/gu, s =>
      Object.hasOwn(upper,s) ? upper[s] : s.charAt(0).toUpperCase()+s.slice(1));
  }
  function headline(n, style = 'auto') {
    if (style === 'full' || n < 1000n) return [number(n), ''];
    const suffixes = ['', 'K', 'M', 'B', 'T'];
    const fixed = style === 'billions';
    let index = fixed ? 3 : 1;
    let divisor = 1000n ** BigInt(index);
    // Round from the original integer at every scale so 999.995K becomes 1.00M.
    let hundredths = (n * 100n + divisor / 2n) / divisor;
    if (hundredths === 0n) return [number(n), ''];
    while (!fixed && index < suffixes.length - 1 && hundredths >= 100000n) {
      index++;
      divisor *= 1000n;
      hundredths = (n * 100n + divisor / 2n) / divisor;
    }
    const digits = number(hundredths / 100n) + '.' + String(hundredths % 100n).padStart(2, '0');
    return [digits, suffixes[index]];
  }

  // Parse each chunk without splitting quoted fields on commas, newlines or chunk boundaries.
  class Delimited {
    constructor(accept, separator) {
      this.accept = accept;
      this.separator = separator;
      this.part = ''; this.row = []; this.state = 0; this.line = 0;
    }
    flushCell() { this.row.push(this.part); this.part = ''; this.state = 0; }
    flushRow() {
      this.flushCell();
      const row = this.row; this.row = [];
      this.line++;
      if (row.length === 1 && !row[0].trim()) return;
      try { this.accept(row); } catch(e) { fail('Row ' + this.line + ' · ' + e.message); }
    }
    feed(input, last = false) {
      if (!this.separator && input.length) {
        const first = input.split(/\r?\n/,1)[0];
        this.separator = first.includes('\t') ? '\t' : !first.includes(',') && first.includes(';') ? ';' : ',';
      }
      for (let i=0;i<input.length;i++) {
        const c = input[i];
        if (this.state === 1) {
          if (c === '"') this.state = 2; else this.part += c;
        } else if (c === '"' && this.state === 2) {
          this.part += '"'; this.state = 1;
        } else if (c === '"' && !this.part && this.state === 0) this.state = 1;
        else if (c === this.separator) this.flushCell();
        else if (c === '\n') this.flushRow();
        else if (c !== '\r') {
          if (this.state === 2 && !/\s/.test(c)) fail('Unexpected text after a closing quote in the CSV file.');
          this.part += c;
        }
      }
      if (last) {
        if (this.state === 1) fail('A quoted CSV field is missing its closing quote.');
        if (this.row.length || this.part || this.state) this.flushRow();
      }
    }
  }

  function dateOf(value) {
    if (value == null || value === '') return '';
    const raw = String(value).trim();
    const m = raw.match(/^(\d{4})[-/](\d{1,2})[-/](\d{1,2})(?:\b|T)/);
    if (m) {
      const dt = m[1]+'-'+m[2].padStart(2,'0')+'-'+m[3].padStart(2,'0');
      if (Number.isFinite(Date.parse(dt)) && new Date(dt).toISOString().slice(0,10) === dt) return dt;
    }
    if (/^\d{10}(?:\d{3})?$/.test(raw)) return new Date(Number(raw)*(raw.length===10 ? 1000 : 1)).toISOString().slice(0,10);
    if (/^\d{4}$/.test(raw)) return raw;
    fail('Invalid date. Use YYYY-MM-DD or a Unix timestamp.');
  }

  function makeSource(title, kind = 'Model summary') {
    return { title, kind, enabled:true, years:new Map(), unknown:0, duplicate:0, notes:[] };
  }
  function add(source, model, amount, date, assignedYear, request = '') {
    if (!amount) return;
    if (typeof model !== 'string' || /^(?:|(?:unknown|unidentified|unspecified)(?:[ _-]model)?|undefined|null|n\/a|未识别.*|未标明.*|未知.*|<synthetic>|-|—)$/i.test(model.trim())) {
      source.unknown++; return;
    }
    const key = norm(model);
    if (/[\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/.test(key) || key.length>200 || /^[=+@\-＝＋＠－]/.test(key))
      fail('Invalid model name. Check the source file.');
    const day = dateOf(date);
    const year = day ? day.slice(0,4) : String(assignedYear);
    if (!source.years.has(year))
      source.years.set(year, { models:new Map(), ids:new Set(), from:'', to:'', assigned:false, count:0, total:0n });
    const data = source.years.get(year);
    const id = String(request ?? '').trim();
    if (id && !/^(?:-|—|n\/a|null|none|0)$/i.test(id)) {
      if (id.length>512 || id.includes('\0')) fail('Invalid request ID.');
      const sig = id+'\0'+key+'\0'+amount;
      if (data.ids.has(sig)) {source.duplicate++;return;}
      data.ids.add(sig);
    }
    data.models.set(key, (data.models.get(key)||0n)+amount);
    data.total += amount; data.count++;
    if (day.length === 10) {
      if (!data.from || day < data.from) data.from = day;
      if (!data.to || day > data.to) data.to = day;
    } else data.assigned = true;
  }
  function finish(source) {
    if (!source.years.size) fail('No usage found. Check the record types, model names and token counts.');
    return source;
  }
  const consuming = new Set(['消耗','消费','使用','consume','consumption','usage','2']);
  function csvReader(source, year, separator) {
    let mapped;
    return new Delimited(row => {
      if (mapped) return mapped(row);
      const fields = row.map(labelKey);
      const col = (...keys) => {
        for (const k of keys) {const i = fields.indexOf(labelKey(k)); if (i>=0) return i;}
        return -1;
      };
      const model = col('模型','模型名称','模型标识','model','model_name','model_id');
      const tokens = col('Tokens','total_tokens','token_used','total','总 Tokens','总 Token 数','Token 总数','总用量','本机可归集 Tokens');
      const input = col('输入 Token','输入 Tokens','输入 Token 数','输入','input_tokens','prompt_tokens','input_text_tokens');
      const output = col('输出 Token','输出 Tokens','输出 Token 数','输出','output_tokens','completion_tokens','output_text_tokens');
      const when = col('时间','日期','date','start_time_iso','start_time','timestamp','created_at','time','年份','year');
      const type = col('类型','类型名称','type','日志类型','log_type');
      const id = col('请求 ID','request_id','response_id');
      const relay = type>=0 && input>=0 && output>=0;
      if (model<0 || (tokens<0 && (input<0 || output<0)))
        fail('Include model and tokens columns, or model, input_tokens and output_tokens.');
      if (relay && col('用户','用户名','用户名称','user','username')>=0)
        fail('This file includes site-wide logs. Export from your personal usage view.');
      if (relay) source.kind = 'New API';
      else if (input>=0 && output>=0) source.kind = 'API usage';
      mapped = r => {
        if (r.length !== fields.length) fail('The number of fields does not match the header.');
        if (relay && !consuming.has(labelKey(r[type]))) return;
        const amount = !relay && tokens>=0 ? integer(r[tokens]) : integer(r[input])+integer(r[output]);
        add(source, r[model], amount, r[when], year, r[id]);
      };
    }, separator);
  }
  function fromCSV(text, year, title='Imported data') {
    const source = makeSource(title);
    csvReader(source,year).feed(text.replace(/^\uFEFF/,''),true);
    return finish(source);
  }
  function fromJSON(text, year, title='Imported data') {
    let obj;
    try { obj=JSON.parse(text.replace(/^\uFEFF/,'')); } catch {fail('Could not parse JSON. Import a usage summary or run the collector on your session logs.');}
    if (!obj || typeof obj !== 'object') fail('Choose a JSON file with model names and token counts.');
    if (obj.success===false) fail('New API returned an error. Check permissions and date range.');
    if (obj.format==='tokenyear/1') {
      if (!Array.isArray(obj.sources)) fail('The collector file is missing its list of sources.');
      const result = [];
      for (const app of obj.sources) {
        if (!Array.isArray(app.rows)) fail('The collector file is missing usage records.');
        if (!app.rows.length) continue;
        const s=makeSource(String(app.name).slice(0,80),'Local collection');
        for (const item of app.rows) add(s,item.model,integer(item.tokens),item.date,obj.year||year);
        if (app.skipped) s.notes.push('Skipped '+number(Number(app.skipped))+' invalid or unidentified '+(Number(app.skipped)===1?'record.':'records.'));
        if (app.errors) s.notes.push('Could not fully read '+number(Number(app.errors))+(Number(app.errors)===1?' file.':' files.'));
        result.push(finish(s));
      }
      if (!result.length) fail('The collector file contains no usable data.');
      return result;
    }
    const source = makeSource(title);
    const rows = Array.isArray(obj) ? obj : obj.daily ?? obj.rows ?? obj.data ?? obj.models;
    if (!Array.isArray(rows)) fail('Import a model list, ccusage daily report, New API dashboard export or TokenYear collector file.');
    const read = (row, dt) => {
      const model = row.modelName ?? row.model_name ?? row.model;
      const direct = row.totalTokens ?? row.total_tokens ?? row.tokens ?? row.token_used ?? row.total;
      let amount;
      if (direct!=null) amount = integer(direct);
      else if (row.inputTokens!=null && row.outputTokens!=null)
        amount = integer(row.inputTokens)+integer(row.outputTokens)+integer(row.cacheReadTokens??0)+integer(row.cacheCreationTokens??0);
      else if (row.input_tokens!=null || row.output_tokens!=null)
        amount = integer(row.input_tokens??0)+integer(row.output_tokens??0);
      else fail('Token counts are missing. Costs and request counts alone cannot determine usage.');
      add(source,model,amount,dt,year,row.request_id ?? row.response_id);
    };
    for (const row of rows) {
      const date = row.date ?? row.created_at ?? row.start_time ?? row.year;
      if (Array.isArray(row.modelBreakdowns)) {
        source.kind='ccusage';
        for(const item of row.modelBreakdowns) read(item,date);
      } else if (row.models && typeof row.models==='object' && !Array.isArray(row.models)) {
        source.kind='ccusage';
        for(const [model,usage] of Object.entries(row.models)) read({...usage,model},date);
      } else if (Array.isArray(row.results)) {
        source.kind='OpenAI';
        for (const item of row.results) read(item,date);
      } else {
        if (row.token_used!=null) source.kind='New API';
        read(row,date);
      }
    }
    return [finish(source)];
  }
  async function fromFile(file,year,progress=()=>{}) {
    if (/\.json$/i.test(file.name)) {
      if (file.size>128*1024*1024) fail('This JSON file exceeds 128 MB. Split it or convert it to CSV.');
      return fromJSON(await file.text(),year,file.name);
    }
    if (!/\.(csv|tsv)$/i.test(file.name)) fail('Choose a CSV, TSV or JSON file.');
    const s=makeSource(file.name), parser=csvReader(s,year,/\.tsv$/i.test(file.name)?'\t':null);
    const reader=new TextDecoder('utf-8',{fatal:true});
    const chunk=1024*1024;
    for (let pos=0;pos<file.size;pos+=chunk) {
      const last = pos+chunk>=file.size;
      const bytes = await file.slice(pos,pos+chunk).arrayBuffer();
      let text;
      try {text=reader.decode(bytes,{stream:!last});} catch {fail('Could not decode the file. Save it as UTF-8 CSV and try again.');}
      parser.feed(text,last);
      progress(Math.min(1,(pos+chunk)/file.size));
    }
    return [finish(s)];
  }

  // Count each matching (request ID, original model, tokens) only once across enabled sources.
  function reconcile(sources, year) {
    const used = [], raw = new Map(), earlier = [];
    let duplicate=0;
    for (const s of sources) {
      const bucket = s.years.get(String(year));
      if (!bucket || !s.enabled) continue;
      let removed = 0n;
      for (const [m,n] of bucket.models) raw.set(m,(raw.get(m)||0n)+n);
      if (earlier.length && bucket.ids.size) {
        for (const sig of bucket.ids) {
          if (earlier.some(set=>set.has(sig))) {
            const [,key,value] = sig.split('\0');
            raw.set(key,raw.get(key)-BigInt(value));
            removed+=BigInt(value); duplicate++;
          }
        }
      }
      if (bucket.ids.size) earlier.push(bucket.ids);
      used.push({source:s, removed});
    }
    return {raw,duplicate,used};
  }
  function rank(raw,options={}) {
    const totals = new Map();
    for (const [key,n] of raw) {
      if (n<=0n) continue;
      const m = canonical(key,options) || key;
      totals.set(m,(totals.get(m)||0n)+n);
    }
    const items = Array.from(totals,([model, tokens]) => ({model,tokens}));
    items.sort((a,b)=>a.tokens===b.tokens ? a.model.localeCompare(b.model,'en') : a.tokens>b.tokens ? -1 : 1);
    return {items,total:items.reduce((sum,r)=>sum+r.tokens,0n)};
  }
  function toCSV(items) {
    const cell = s => '"'+s.replaceAll('"','""')+'"';
    return '\uFEFFmodel,tokens\r\n' + items.map(({model,tokens})=>cell(model)+','+tokens+'\r\n').join('');
  }

  const api = {colors,names,number,integer,canonical,family,display,headline,makeSource,add,
    finish,csvReader,fromCSV,fromJSON,fromFile,reconcile,rank,toCSV};
  if (typeof module!=='undefined' && module.exports) module.exports=api;
  else root.TokenCore=api;
})(globalThis);
