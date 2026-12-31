/* Loaded only by TokenYear.exe on its private loopback port. */
(function () {
  'use strict';
  const $=id=>document.getElementById(id);
  const labels={
    codex:'Codex',claude:'Claude Code',antigravity:'Antigravity',
    harness:'DeepSeek Harness',gemini:'Gemini CLI',relay:'New API relay'
  };
  const art={
    codex:'<path d="M6 6 12 12 6 18M13 18H19"/>',
    claude:'<path d="M12 3v18M3 12h18M5.6 5.6l12.8 12.8m0-12.8L5.6 18.4M8.5 3.7l7 16.6M3.7 15.5l16.6-7M3.7 8.5l16.6 7M8.5 20.3l7-16.6"/>',
    antigravity:'<path d="M2.7 17.5C8.6 16.8 8.6 6.2 12 6.2s3.4 10.6 9.3 11.3" stroke-width="3.3"/>',
    harness:'<path d="M3 8.5c6-2 10 9 16 2M3 13c6-2 10 9 16 2M17 7.5l4-2-.8 4.5"/>',
    gemini:'<path d="M12 2c1.2 6.8 3.2 8.8 10 10-6.8 1.2-8.8 3.2-10 10-1.2-6.8-3.2-8.8-10-10C8.8 10.8 10.8 8.8 12 2Z"/>',
    relay:'<path d="M3 8h17l-4-4M21 16H4l4 4"/>'
  };
  const picker=document.createElement('section');
  picker.id='setup';
  picker.hidden=true;
  picker.setAttribute('aria-label','Choose data sources');
  picker.innerHTML=`
    <div class="picker">
      <div class="picker-title">
        <div><h2>Create your report</h2><p>Select the sources to include.</p></div>
        <select id="pick-year" aria-label="Report year"></select>
      </div>
      <div class="picker-list" id="app-list"></div>
      <div class="picker-list" id="relay-box">
        <div id="relay-entry"></div>
        <div id="credentials" hidden>
          <label for="relay-site">Relay URL</label>
          <input id="relay-site" type="text" inputmode="url" autocapitalize="none" autocomplete="off" placeholder="https://relay.example.com" spellcheck="false" maxlength="2048">
          <label for="relay-key">Dashboard token or API key</label>
          <input id="relay-key" type="password" placeholder="nap_… or sk-…" autocapitalize="none" autocomplete="new-password" spellcheck="false" maxlength="520">
          <p id="key-hint"></p>
          <p id="relay-warning" hidden>Using this relay with a selected app? Choose one source for those requests to avoid counting them twice.</p>
        </div>
      </div>
      <div id="scan-info" role="status" hidden></div>
      <div class="picker-buttons">
        <button id="skip-setup" class="plain"></button>
        <button id="generate" class="primary" type="button">Generate report</button>
      </div>
    </div>`;
  document.body.insertBefore(picker,document.querySelector('main'));

  let session=location.hash.slice(1);
  try {
    if(session) sessionStorage.setItem('tokenyear-session',session);
    else session=sessionStorage.getItem('tokenyear-session');
  } catch { /* A single page load still works with storage disabled. */ }
  if (location.hash) history.replaceState(null,'','/');
  const api=(endpoint,params={},options={})=>fetch('/api/'+endpoint,{
    method:'POST',cache:'no-store',credentials:'omit',redirect:'error',
    headers:{'Content-Type':'application/json','X-TokenYear':session||''},
    body:JSON.stringify(params),...options
  });
  // No relay URL, key or usage data is stored in browser storage.
  const keepAlive=()=>api('ping').catch(()=>{});
  const beat=setInterval(keepAlive,30000);
  addEventListener('pagehide',e=>{
    if(e.persisted)return;
    clearInterval(beat);
    $('relay-key').value='';
    api('close',{}, {keepalive:true}).catch(()=>{});
  });

  const entries={};
  for(const [id,name] of Object.entries(labels)) {
    const row=document.createElement('label');
    row.className='app-option '+id;
    row.innerHTML=`<i class="app-icon"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">`+art[id]+`</svg></i>
      <span class="app-title"></span><small></small>
      <input type="checkbox" id="pick-`+id+`"><span class="tick" aria-hidden="true"></span>`;
    row.querySelector('.app-title').textContent=name;
    const input=row.querySelector('input');
    input.setAttribute('aria-label',name);
    input.onchange=()=>{
      resetStatus();selectState();
      if(id==='relay' && input.checked) {
        $('relay-site').focus({preventScroll:true});
        requestAnimationFrame(()=>action.scrollIntoView({block:'nearest'}));
      }
    };
    entries[id]={row,input,status:row.querySelector('small')};
    $(id==='relay'?'relay-entry':'app-list').append(row);
  }
  const ids=Object.keys(entries);
  const localIDs=ids.filter(id=>id!=='relay');
  const action=$('generate'), skip=$('skip-setup'), site=$('relay-site'), key=$('relay-key');
  let editor, detected=new Set(), connected=false, first=true, running=null, pending=null;
  const selected=()=>localIDs.filter(id=>entries[id].input.checked);
  const relayOn=()=>entries.relay.input.checked;
  const isRecent=()=>/^(?:Bearer\s+)?sk-/i.test(key.value.trim());
  function status(id,txt,kind='') {
    entries[id].row.dataset.state=kind;
    entries[id].status.textContent=txt;
  }
  function notice(message='',kind='') {
    $('scan-info').hidden=!message;
    $('scan-info').textContent=message;
    $('scan-info').className=kind;
  }
  function resetStatus() {
    if(!connected||running)return;
    pending=null;
    notice();
    for(const id of localIDs)status(id,detected.has(id)?'Detected':'No logs found',detected.has(id)?'found':'');
    status('relay','Optional');
  }
  function selectState() {
    const enabled=relayOn();
    $('credentials').hidden=!enabled || !!running || !!pending;
    if (!enabled) key.value='';
    $('key-hint').textContent=isRecent()?
      'An sk- key only returns recent requests for that key. Use a read-only dashboard token for account history.':
      'Use a read-only dashboard token for history. Your key is sent only to this site and is never saved by TokenYear.';
    $('key-hint').className=isRecent()?'limited':'';
    $('relay-warning').hidden=!enabled||!selected().length;
    for(const id of ids)entries[id].input.disabled=!!running||!connected||!!pending;
    $('pick-year').disabled=!!running||!!pending;
    skip.textContent=running?'Cancel scan':pending?'Try again':first?'Import files instead':'Back to report';
    action.disabled=!connected || !!running || (!selected().length&&!enabled);
    action.textContent=running?'Scanning…':pending?'View report':'Generate report';
  }
  site.oninput=key.oninput=()=>{resetStatus();selectState();};
  $('pick-year').onchange=()=>{resetStatus();selectState();};
  function hide(){
    key.value='';
    picker.hidden=true;
    document.body.classList.remove('choosing');
    first=false;
    pending=null;
    editor.show();
  }
  function choose(){
    if(running)return;
    document.body.classList.remove('focus');
    document.body.classList.add('choosing');
    picker.hidden=false;
    $('pick-year').replaceChildren(...Array.from($('year').options,o=>new Option(o.text,o.value)));
    $('pick-year').value=$('year').value;
    resetStatus();
    selectState();
    picker.scrollTop=0;
  }
  function display(result) {
    const {sources,year,messages,recent}=result;
    editor.apply(sources,year,messages);
    hide();
  }
  skip.onclick=()=>{
    if(running){running.abort();return;}
    if(pending){resetStatus();selectState();return;}
    const importFiles=first;
    hide();
    if(importFiles)$('files').click();
  };

  async function readResults(response,onEvent) {
    if(!response.ok) throw new Error(response.status===409?'A scan is finishing. Try again shortly.':'Reopen TokenYear to start a new session.');
    const reader=response.body.getReader();
    const decoder=new TextDecoder();
    let fragment='',complete=false;
    for(;;){
      const {value,done}=await reader.read();
      if(done)break;
      const lines=(fragment+decoder.decode(value,{stream:true})).split('\n');
      fragment=lines.pop();
      for(const line of lines){
        if(!line.trim())continue;
        const msg=JSON.parse(line);
        if(msg.type==='complete')complete=true;
        else onEvent(msg);
      }
    }
    if(!complete)throw new Error('The scan stopped early. Please try again.');
  }
  async function generate(){
    if(pending){display(pending);return;}
    if(running || action.disabled)return;
    if(relayOn() && (!site.value.trim()||!key.value.trim())){
      notice('Enter your relay URL and access key.','limited');
      (!site.value.trim()?site:key).focus();
      return;
    }
    const year=Number($('pick-year').value), apps=selected(), recent=relayOn()&&isRecent();
    const order=relayOn()?apps.concat('relay'):apps;
    const resultMap=new Map(), messages=[];
    const controller=new AbortController();
    running=controller;
    for(const id of order)status(id,'Starting…','scanning');
    notice('Reading usage for '+year+'. Large histories can take a few minutes.');
    selectState();
    try {
      const request=api('scan',{year,apps,site:relayOn()?site.value.trim():'',key:relayOn()?key.value.trim():''},{signal:controller.signal});
      key.value='';
      await readResults(await request,msg=>{
        const id=msg.app;
        if(msg.type==='progress'){
          const unit=id==='relay'?(recent?'request':'days'):'files';
          const progress=msg.total?(msg.done||0).toLocaleString('en-US')+' / '+msg.total.toLocaleString('en-US')+' '+unit:'Scanning…';
          status(id,progress,'scanning');
        }else if(msg.type==='result'){
          if(msg.error) {
            status(id,'Unavailable','limited');
            messages.push(labels[id]+' — '+msg.error);
            return;
          }
          const src=msg.source;
          try{
            const [source]=window.TokenCore.fromJSON(JSON.stringify({format:'tokenyear/1',year,sources:[src]}),year);
            source.kind=id==='relay'?'New API':'Local logs';
            source.nativeId=id;
            if(id==='relay'&&recent)source.notes.push('This key only returned recent requests. The annual total may be incomplete.');
            resultMap.set(id,source);
            const count=source.years.get(String(year)).total;
            status(id,window.TokenCore.headline(count).join('')+' tokens','found');
          }catch{
            status(id,'Unavailable','limited');
            messages.push(labels[id]+' — No usable records for this year.');
          }
        }
      });
      const sources=order.filter(id=>resultMap.has(id)).map(id=>resultMap.get(id));
      if(!sources.length){
        notice(messages.join('\n')||'No usage was found for this year.','limited');
      }else {
        const result={sources,year,messages};
        if(messages.length){
          pending=result;
          notice(messages.join('\n')+'\nYou can still view the available results.','limited');
        }else display(result);
      }
    }catch(error) {
      const interrupted=controller.signal.aborted;
      running=null;
      resetStatus();
      notice(interrupted?'Scan canceled. Your previous report is unchanged.':
        (error instanceof TypeError?'Connection lost. Reopen TokenYear and try again.':error.message),'limited');
    }finally{
      running=null;
      key.value='';
      selectState();
    }
  }
  action.onclick=generate;
  key.onkeydown=e=>{if(e.key==='Enter'){e.preventDefault();generate();}};
  async function start(callbacks) {
    editor=callbacks;
    choose();
    for(const id of localIDs)status(id,'Checking…');
    try{
      const r=await api('detect');
      if(!r.ok)throw new Error();
      detected=new Set((await r.json()).apps);
      connected=true;
      entries.gemini.row.hidden=!detected.has('gemini');
      for(const id of localIDs) entries[id].input.checked=detected.has(id);
      resetStatus();
    }catch{
      notice('This session has expired. Reopen TokenYear or import a file instead.','limited');
    }
    selectState();
  }
  window.TokenDesktop={start,choose};
})();
