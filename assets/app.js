/* TokenYear · session-only editor shared by the HTML and desktop releases. */
(function () {
  'use strict';
  const C=window.TokenCore, $=id=>document.getElementById(id);
  const preset=null; // Replaced only in a private, explicitly populated offline build.
  const example="model,tokens\ngpt-5.4,5120781260\ngemini-3.1-pro-high,2150377811\ngemini-3.1-pro-medium,869410200\nclaude-opus-4.6,2182900424\ngpt-5.3-codex,1620040122\ndeepseek-v4-pro,1193750023\nclaude-sonnet-4.6,938155004\ngemini-3-flash,651120198\ngpt-5-mini,378964812\nqwen3-coder,215500163\ngemini-2.5-pro,92045802\ndeepseek-v4-flash,15212890\ngpt-4o-mini,2916063\ncodex-auto-review,90501";
  const icons={
    shield:'M12 3 4 6v6c0 5 5 8 8 9 3-1 8-4 8-9V6z M8.7 12l2.4 2.4 4.7-5',
    download:'M12 3v12m-5-5 5 5 5-5M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4',
    upload:'M12 15V3m-5 5 5-5 5 5M4 14v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4',
    book:'M12 6C9 4 5 4 2 5v14c3-1 7-1 10 1 3-2 7-2 10-1V5c-3-1-7-1-10 1v14',
    plus:'M5 12h14M12 5v14', minus:'M5 12h14',right:'m9 6 6 6-6 6', close:'M6 6l12 12M6 18 18 6',
    terminal:'M4 4h16q2 0 2 2v12q0 2-2 2H4q-2 0-2-2V6q0-2 2-2Z M6 9l3 3-3 3m6 0h5',
    table:'M4 4h16q1 0 1 1v14q0 1-1 1H4q-1 0-1-1V5q0-1 1-1Z M3 9h18M3 14.5h18M10 9v11',
    photo:'M5 3h14q2 0 2 2v14q0 2-2 2H5q-2 0-2-2V5q0-2 2-2Z M3 17l5-5 5 5m-2-2 5-5 5 5M9 8a1 1 0 1 1-2 0 1 1 0 1 1 2 0',
    reset:'M4 5v5h5m-5 0a8.6 8.6 0 1 1 0 5',
    expand:'M4 9V4h5m6 0h5v5m0 6v5h-5M4 15v5h5',
    shrink:'M9 4v5H4m11-5v5h5m0 6h-5v5m-6 0v-5H4',
    sliders:'M3 7h3m4 0h11M3 17h11m4 0h3M10 7a2 2 0 1 1-4 0 2 2 0 1 1 4 0m8 10a2 2 0 1 1-4 0 2 2 0 1 1 4 0',
    demo:'M5 19v-5m7 5V5m7 14V9',
    copy:'M8 8h13v13H8zM15 5V3H3v12h2',
    file:'M14 3H5v18h14V8zM14 3v5h5M9 12h6m-6 4h5'
  };
  function element(tag,cls='',text='') {
    const el=document.createElement(tag);el.className=cls;el.textContent=text;return el;
  }
  function setIcon(target,name) {
    // All SVG paths are application constants. No imported strings enter innerHTML.
    target.innerHTML='<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="'+icons[name]+'"/></svg>';
    return target;
  }
  const glyph=(name,cls='')=>setIcon(element('i',cls),name);
  document.querySelectorAll('[data-icon]').forEach(i=>setIcon(i,i.dataset.icon));
  function button(label,fn,cls='outline',icon='') {
    const b=element('button',cls,label);b.type='button'; b.onclick=fn;
    if(icon) b.prepend(glyph(icon));return b;
  }
  function iconBtn(title,name,fn) {
    const b=button('',fn,'icon',name);b.title=title;b.setAttribute('aria-label',title);return b;
  }

  const now=new Date().getFullYear();
  let year=String(preset?.year || now), sources=[], colors={...C.colors}, zoom=null;
  let ranking, selection, lastModel=preset?.last || 'gemini-2.5-pro', busy=false, shown=0;
  let timer=0, issue='';
  const desktop=window.TokenDesktop;
  const stage=$('stage'), canvas=$('poster'), dialog=$('dialog');
  const content=$('modalContent'), footer=$('modalFooter');
  const viewYear=()=>sources.some(s=>s.example);
  const quantity=(n,noun)=>C.number(n)+' '+noun+(n===1||n===1n?'':'s');
  const tokenCount=n=>quantity(n,'token');
  function tell(text) {
    clearTimeout(timer);
    $('toast').textContent=text;$('toast').hidden=false;
    timer=setTimeout(()=>$('toast').hidden=true,3200);
  }
  function openDialog(heading, ...actions) {
    $('modalHeading').textContent=heading;content.replaceChildren();footer.replaceChildren(...actions);
    if(!dialog.open) dialog.showModal();
    content.scrollTop=0;
  }
  const close=()=>dialog.close();
  const cancel=()=>button('Cancel',close);
  const append=(tag,text,cls='')=>{const el=element(tag,cls,text);content.append(el);return el;};
  const text=(s)=>append('p',s);
  const title=(s)=>append('h3',s);
  $('dismiss').onclick=close;
  dialog.onclick=e=>{if(e.target===dialog){
    const box=dialog.getBoundingClientRect();
    if(e.clientX<box.left||e.clientX>box.right||e.clientY<box.top||e.clientY>box.bottom) close();
  }};
  function saveFile(blob,name) {
    const a=element('a'), url=URL.createObjectURL(blob);
    a.download=name; a.href=url;document.body.append(a);a.click();a.remove();
    setTimeout(()=>URL.revokeObjectURL(url),30000);
  }
  const saveText=(value,name)=>saveFile(new Blob([value],{type:'text/csv;charset=utf-8'}),name);
  function exportPNG() {
    if (!ranking.items.length || busy) return;
    const filename='TokenYear-'+year+(viewYear()?'-demo':'')+'.png';
    $('save').disabled=true;
    canvas.toBlob(blob=>{
      $('save').disabled=!ranking.items.length || busy;
      if(blob) {saveFile(blob,filename);tell('Saved '+filename);}
      else tell('The image is too large for this browser. Try showing fewer models.');
    },'image/png');
  }
  function exportCSV() {
    saveText(C.toCSV(ranking.items),'TokenYear-'+year+(viewYear()?'-demo':'')+'.csv');
  }
  $('save').onclick=exportPNG;$('csv').onclick=exportCSV;

  function setYearOptions() {
    const years=new Set([year]);
    for(let i=now;i>=2020;i--)years.add(String(i));
    for(const s of sources)for(const y of s.years.keys())years.add(y);
    $('year').replaceChildren(...Array.from(years).sort().reverse().map(y=>new Option(y,y)));
    $('year').value=year;
  }
  function showPreview(on) {
    document.body.classList.toggle('edit',!on);
    $('editorTab').setAttribute('aria-pressed',String(!on));
    $('previewTab').setAttribute('aria-pressed',String(on));
    if(on) resize();
  }
  $('previewTab').onclick=$('returnPreview').onclick=()=>showPreview(true);
  $('editorTab').onclick=()=>showPreview(false);
  function focusView() {
    const on=document.body.classList.toggle('focus');
    const label=on?'Exit focus mode':'Focus mode';
    $('expand').replaceChildren(glyph(on?'shrink':'expand'));
    $('expand').setAttribute('aria-label',label);$('expand').title=label;
    zoom=null;resize();
  }
  $('expand').onclick=focusView;
  document.addEventListener('keydown',e=>{
    if(e.key==='Escape' && !dialog.open && document.body.classList.contains('focus')) focusView();
  });
  let autoWidth=0;
  function resize() {
    if (!stage.clientWidth || $('artboard').hidden) return;
    const pad=2*parseFloat(getComputedStyle($('mat')).paddingLeft);
    const space=stage.clientWidth-pad;
    const fit=(stage.clientHeight-pad)*canvas.width/canvas.height;
    // Keep long rankings readable; the stage scrolls independently of the controls.
    autoWidth=Math.min(space,Math.max(Math.min(476,space),fit),880);
    const width=zoom===null ? autoWidth : Math.min(2350,Math.max(170,1080*zoom));
    $('artboard').style.width=Math.round(width)+'px';
    canvas.classList.toggle('enlarged',zoom!==null);
    $('scale').textContent=zoom===null?'Fit':Math.round(width/1080*100)+'%';
    $('minus').disabled=width<=171;$('plus').disabled=width>=2349;
  }
  function enlarge(factor) {
    const before=$('artboard').getBoundingClientRect().width;
    if(!before) return;
    zoom=factor===null?null:Math.min(2350,Math.max(170,before*factor))/1080;
    resize();
    const after=$('artboard').getBoundingClientRect().width;
    stage.scrollLeft=(stage.scrollWidth-stage.clientWidth)/2;
    if (zoom===null || !stage.scrollTop) stage.scrollTop=0;
    else stage.scrollTop=stage.scrollTop*after/before;
  }
  $('plus').onclick=()=>enlarge(1.2);$('minus').onclick=()=>enlarge(1/1.2);
  $('scale').onclick=()=>enlarge(null);
  canvas.onclick=()=>enlarge(zoom===null?1.5:null);
  new ResizeObserver(resize).observe(stage);

  function modelLimit() {
    const mode=$('limit').value;
    $('byNumber').hidden=mode!=='custom';$('byModel').hidden=mode!=='model';
    if(mode==='model') {
      const index=ranking.items.findIndex(r=>r.model===lastModel);
      if(index<0 && ranking.items.length) lastModel=ranking.items[Math.min(ranking.items.length,10)-1].model;
      $('last').replaceChildren(...ranking.items.map(r=>new Option(C.display(r.model),r.model)));
      $('last').value=lastModel;
      return $('last').selectedIndex+1;
    }
    if(mode==='custom')return Math.max(1,Math.min(200,Math.floor(Number($('count').value)||1)));
    return mode==='all' ? ranking.items.length : Number(mode);
  }
  function paint() {
    const limit=modelLimit(), empty=ranking.items.length===0;
    $('empty').hidden=!empty;$('artboard').hidden=empty;
    for(const id of ['csv','save','details','minus','plus','scale'])$(id).disabled=empty||busy;
    $('swatches').replaceChildren(...Object.keys(C.colors).slice(0,5).map(f=>{
      const dot=element('i');dot.style.backgroundColor=colors[f];dot.title=C.names[f];return dot;
    }));
    $('size').textContent='';
    if(empty) {
      $('emptyTitle').textContent=sources.length?'No usage selected for this year':'Add your first data source';
      $('emptyMessage').textContent=sources.length?'Check your selected sources and year.':'Import a file or enter model names and token counts manually.';
      $('emptyAction').textContent=sources.length?'Data & settings':'Choose files';
      $('summary').textContent='No report yet';
      return;
    }
    shown=window.drawPoster(canvas,{year,...ranking,unit:$('unit').value,limit,colors});
    $('size').textContent=canvas.width+' × '+canvas.height;
    const count=quantity(ranking.items.length,'model');
      const visible=shown<ranking.items.length ? shown+' of '+count : count;
    $('summary').textContent=tokenCount(ranking.total)+' · '+visible;
    $('summary').title=$('summary').textContent;
    if(shown<Math.min(limit,ranking.items.length))tell('The image reached its height limit. Export all models as CSV for the complete list.');
    resize();
  }
  function sourceList() {
    $('demoTag').hidden=!viewYear();$('restore').hidden=sources.length>0;
    const warnings=[];
    if(issue) warnings.push(issue);
    let unknown=0,duplicates=selection.duplicate;
    const countModels=new Set();
    let overlap=false;
    $('sources').replaceChildren();
    sources.forEach((s,index)=>{
      const bucket=s.years.get(year);
      const el=element('div','source');
      if(s.example) el.append(glyph('demo','file-icon'));
      else {
        const checkbox=element('input');checkbox.type='checkbox';checkbox.checked=s.enabled;
        checkbox.setAttribute('aria-label','Include '+s.title);
        checkbox.onchange=()=>{s.enabled=checkbox.checked;s.pending=false;issue='';update();};
        el.append(checkbox);
      }
      const btn=button('',()=>sourceDetail(s),'source-name');
      const info=bucket?quantity(bucket.models.size,'model ID')+' · '+tokenCount(bucket.total)
        :'Available in '+Array.from(s.years.keys()).sort().join(', ');
      const text=s.pending?'Check for overlap before including':s.example?'Replaced on first import':info;
      btn.append(element('strong','',s.title),element('small','',text));
      btn.title=s.title+' · '+info+' · View source details';
      el.append(btn);
      el.append(iconBtn('Remove '+s.title,'close',()=>{
        sources.splice(index,1);issue='';update();
      }));
      $('sources').append(el);
      if(!s.enabled||!bucket) return;
      duplicates+=s.duplicate;unknown+=s.unknown;
      for(const key of bucket.models.keys()) {
        const m=C.canonical(key);
        if(countModels.has(m))overlap=true;
      }
      for(const key of bucket.models.keys())countModels.add(C.canonical(key));
    });
    if(duplicates) warnings.push('Removed '+quantity(duplicates,'duplicate record')+' with matching request IDs, models and token counts.');
    if(unknown) warnings.push('Skipped '+quantity(unknown,'record')+' with no identifiable model.');
    if(overlap && selection.used.some(u=>!u.source.nativeId||u.source.nativeId==='relay'))
      warnings.push('Sources share models. If an app used this relay, include those requests only once.');
    for (const s of sources) {
      if (s.enabled && s.years.has(year) && s.notes.length) warnings.push(s.title+' · '+s.notes.join(' '));
    }
    $('notice').textContent=warnings.join(' ');$('notice').hidden=!warnings.length;
  }
  function rerank() {
    ranking=C.rank(selection.raw,{effort:$('effort').checked,dates:$('dates').checked});
    paint();
  }
  function update() {
    setYearOptions();
    selection=C.reconcile(sources,year);
    sourceList();rerank();
  }
  function demo() {
    const sample=C.fromCSV(example,year,'Sample data');
    sample.example=true;
    sources=[sample];issue='';update();
  }
  $('year').onchange=()=>{
    year=$('year').value;issue='';
    if(viewYear())demo();else update();
  };
  $('effort').onchange=$('dates').onchange=rerank;
  $('limit').onchange=$('unit').onchange=paint;
  $('last').onchange=()=>{lastModel=$('last').value;paint();};
  $('count').onchange=()=>{
    $('count').value=Math.min(200,Math.max(1,Math.floor(+$('count').value||1)));paint();
  };
  $('reset').onclick=()=>{
    colors={...C.colors};$('limit').value='10';$('unit').value='auto';$('count').value='10';
    $('effort').checked=$('dates').checked=true;zoom=null;lastModel='gemini-2.5-pro';rerank();
    stage.scrollTop=0;tell('Report settings reset. Your sources are unchanged.');
  };
  $('restore').onclick=demo;
  $('emptyAction').onclick=()=>{
    if(!sources.length) $('files').click();
    else {
      if(document.body.classList.contains('focus')) focusView();
      showPreview(false);$('editor').scrollTop=0;
      if(!matchMedia('(max-width:780px)').matches) $('year').focus();
    }
  };

  function addBatch(batch) {
    if(!batch.length)return;
    const selectYear=new Set(batch.flatMap(s=>Array.from(s.years.keys())));
    if(viewYear() || !sources.length) {
      sources=[];
      if(!selectYear.has(year))year=Array.from(selectYear).sort().pop();
    }
    for(const s of batch) {
      const match=sources.some(old=>{
        if(!old.enabled || (old.file && old.file===s.file) || (old.nativeId && s.nativeId)) return false;
        for(const [y,bucket] of s.years) {
          const earlier=old.years.get(y);
          if(!earlier)continue;
          if(bucket.count===bucket.ids.size && earlier.count===earlier.ids.size)continue;
          const models=new Set(Array.from(earlier.models.keys(),k=>C.canonical(k)));
          for(const k of bucket.models.keys())if(models.has(C.canonical(k)))return true;
        }
        return false;
      });
      if(match){s.enabled=false;s.pending=true;}
      sources.push(s);
    }
    zoom=null;stage.scrollTop=0;
  }
  async function sameFile(a,b) {
    if (a.size!==b.size) return false;
    const step=1024*1024;
    for(let i=0;i<a.size;i+=step) {
      const first=new Uint8Array(await a.slice(i,i+step).arrayBuffer());
      const second=new Uint8Array(await b.slice(i,i+step).arrayBuffer());
      for(let j=0;j<first.length;j++) if(first[j]!==second[j])return false;
    }
    return true;
  }
  async function loadFiles(files) {
    if(!files.length || busy || document.body.classList.contains('choosing')) return;
    busy=true;issue='';$('drop').disabled=$('manual').disabled=$('save').disabled=true;
    const problems=[], good=[], known=new Set(sources.map(s=>s.file).filter(Boolean));
    const drop=$('dropTitle'), original=drop.innerHTML;
    try {
      for(const file of files) {
        try {
          drop.textContent='Reading files…';
          for(const prev of known) if(await sameFile(prev,file))throw new Error('A file with the same contents is already loaded.');
          const set=await C.fromFile(file,year,f=>drop.textContent='Reading '+Math.floor(f*100)+'%');
          for(const s of set)s.file=file;
          good.push(...set);known.add(file);
        } catch(e) {problems.push(file.name+' · '+e.message);}
      }
      addBatch(good);
    } finally {
      busy=false;$('drop').disabled=$('manual').disabled=false;
      drop.innerHTML=original;issue=problems.join(' ');update();
      if(problems.length) {
        openDialog('Import issues',button('Got it',close,'primary'));
        problems.forEach(msg=>text(msg));
      }else if(good.length)tell(good.some(s=>s.pending)?'Review the unchecked sources for duplicate usage.':'Imported '+quantity(good.length,'source'));
    }
  }
  $('files').onchange=e=>{const batch=Array.from(e.target.files);e.target.value='';loadFiles(batch);};
  $('drop').onclick=()=>$('files').click();
  document.addEventListener('dragover',e=>{
    if(!e.dataTransfer.types.includes('Files'))return;
    e.preventDefault();if(!dialog.open) document.body.classList.add('drag');
  });
  document.addEventListener('dragleave',e=>{if(!e.relatedTarget)document.body.classList.remove('drag');});
  document.addEventListener('drop',e=>{
    if(!e.dataTransfer.files.length)return;
    e.preventDefault();document.body.classList.remove('drag');
    if(!dialog.open && !document.body.classList.contains('choosing'))loadFiles(Array.from(e.dataTransfer.files));
  });
  function manual(previous) {
    const area=element('textarea'), error=element('p','error');
    const entryYear=previous?Array.from(previous.years.keys())[0]:year;
    area.placeholder='gpt-5.4  1250000\ngemini-3.1-pro-high  820000';
    area.id='paste';area.spellcheck=false;area.value=previous?.manual||'';
    const submit=()=>{
      try {
        const s=C.makeSource('Manual entry · '+entryYear,'Manual entry');
        let i=0;
        for(const line of area.value.trim().split(/\r?\n/)) {
          i++;
          if(!line.trim() || i===1 && /^(模型|model)[\s,，]+tokens$/i.test(line.trim()))continue;
          const m=line.trim().match(/^(.+?)(?:\s*[,，]\s*|\s+)["“]?([\d,]+)["”]?$/);
          if(!m)throw new Error('Check line '+i+'. Enter a model name and a whole number.');
          C.add(s,m[1].replace(/^"(.*)"$/,'$1'),C.integer(m[2]),'',entryYear);
        }
        C.finish(s);s.manual=area.value;
        if(previous) {
          s.enabled=previous.enabled;sources[sources.indexOf(previous)]=s;year=entryYear;
        }else addBatch([s]);
        issue='';close();update();
      } catch(e){error.textContent=e.message;}
    };
    openDialog(previous?'Edit usage':'Enter usage',cancel(),button(previous?'Save changes':'Add usage',submit,'primary'));
    text('Enter one model and token count per line, separated by a space, comma or tab. You can also paste two columns from a spreadsheet.');
    const lab=append('label',entryYear+' · Model and tokens');lab.htmlFor=area.id;
    content.append(area,error);
    area.focus();
  }
  $('manual').onclick=()=>manual();

  function listAmounts(items) {
    for(const entry of items) {
      const row=append('div','','totals'), name=element('span','',C.display(entry.model));
      name.style.color=colors[C.family(entry.model)];
      row.append(name,element('strong','',C.number(entry.tokens)));
    }
  }
  function sourceDetail(s) {
    openDialog(s.title,...(s.manual?[button('Edit entry',()=>manual(s),'primary')]:[]));
    text(s.kind+' · '+(s.enabled?'Included':'Excluded'));
    if(s.nativeId && s.nativeId!=='relay') text('Based on available local logs. Deleted, cloud-only and other-device sessions may be missing.');
    if(s.example)text('These numbers are fictional. Your first import replaces the sample.');
    for(const [y,data] of s.years) {
      title(y+' · '+tokenCount(data.total));
      if(data.from)text('Records from '+data.from+' to '+data.to+'.');
      if(data.assigned)text('Some records only specify a year. Entries without a date use the year selected at import.');
      const removed=selection.used.find(u=>u.source===s)?.removed;
      if(removed && year===y)text('Removed '+tokenCount(removed)+' already counted in other sources.');
      const originals=Array.from(data.models,([model,tokens])=>({model,tokens}));
      listAmounts(originals.sort((a,b)=>a.tokens===b.tokens?0:a.tokens>b.tokens?-1:1));
    }
    for(const note of s.notes)text(note);
  }
  $('details').onclick=()=>{
    openDialog('All models',button('Export CSV',exportCSV,'primary','download'));
    text(year+' · '+tokenCount(ranking.total)+' · '+quantity(ranking.items.length,'model'));
    if(shown<ranking.items.length) text('The image shows the top '+shown+'. All models below count toward the total.');
    listAmounts(ranking.items);
  };
  $('palette').onclick=()=>{
    let next={...colors};
    const save=()=>{colors=next;close();paint();};
    function fields() {
      content.replaceChildren();text('Choose a color for each model family. Codex Auto Review uses the GPT color.');
      for(const [f,v] of Object.entries(next)) {
        const row=append('label','','field'), value=element('code','',v.toUpperCase());
        const input=element('input');input.type='color';input.value=v;
        input.setAttribute('aria-label',C.names[f]+' color');
        input.oninput=()=>{next[f]=input.value;value.textContent=input.value.toUpperCase();};
        row.append(element('span','',C.names[f]),value,input);
      }
    }
    openDialog('Model colors',button('Restore defaults',()=>{next={...C.colors};fields();}),button('Apply colors',save,'primary'));
    fields();
  };
  function collect() {
    if(dialog.open)close();
    if(desktop){desktop.choose();return;}
    openDialog('Collect local usage',button('Import file',()=>{close();$('files').click();},'primary','upload'));
    title('Use TokenYear.exe on Windows');
    text('Open the portable Windows app to find local logs, choose your apps and generate a report. No setup is required.');
    title('New API relay');
    text('The Windows app can also read New API usage. Enter your relay URL and a read-only dashboard token there. An sk- key only returns recent requests for that key.');
    title('Already have a file?');
    text('Import a usage CSV or JSON here. This standalone page works offline and cannot scan your computer or contact a relay.');
  }
  $('collector').onclick=collect;
  $('guideBtn').onclick=()=>{
    openDialog('Guide',button(desktop?'Choose sources':'Collect local usage',collect),button('CSV template',()=>saveText('\uFEFFmodel,tokens\r\ngpt-5.4,1250000\r\ngemini-3.1-pro,820000\r\n','TokenYear-template.csv'),'primary','download'));
    if(desktop){
      title('Choose sources');
      text('Select the apps used on this device. Local logs are grouped by UTC date. Deleted, cloud-only and other-device sessions may be missing.');
      text('For New API, use a read-only dashboard token for account history. An sk- API key covers only recent requests for that key. Choose the relay or its client to avoid double counting.');
    }
    title('Add your data');
    text('Paste two columns or drop in a model summary, New API log, OpenAI usage CSV or ccusage daily JSON. Your first import replaces the sample.');
    title('Check the year and sources');
    text('Dates follow the calendar year in the file. Unix timestamps use UTC. Undated totals stay in the year selected at import. Select a source name to check its dates.');
    text('TokenYear skips identical files and repeated requests with the same ID, model and token count. When IDs are missing, check for overlap before enabling another source.');
    title('Customize the report');
    text('Merge reasoning levels or dated versions to update the ranking. Choose “End at model” to set the last visible row. Hidden models still count toward the total. Click the image to zoom and press Esc to exit focus mode.');
    title('Save your work');
    text('Export your work before closing or refreshing the page. The CSV includes every model in the total. The PNG matches the preview.');
    if(desktop){
      const licenses=append('a','Third-party notices','text-btn');
      licenses.href='/THIRD_PARTY_NOTICES.txt'; licenses.target='_blank'; licenses.rel='noopener noreferrer';
    }
  };
  if(desktop){
    const collector=$('collector');
    collector.classList.add('native');
    collector.replaceChildren(glyph('sliders'),'Choose sources',glyph('right'));
    $('drop').before(collector);
    update();
    desktop.start({
      show:()=>{showPreview(true);resize();},
      apply:(batch,nextYear,messages)=>{
        year=String(nextYear);
        // A new scan replaces the previous scan. Keep user-imported files and manual entries.
        sources=sources.filter(s=>!s.nativeId&&!s.example);
        addBatch(batch);
        issue=messages.join(' ');
        update();
        stage.scrollTop=0;
        if(batch.some(s=>s.pending))tell('Check the unchecked sources for duplicate usage.');
      }
    });
  } else if(preset?.collected) {
    sources=C.fromJSON(JSON.stringify(preset.collected),year);
    update();
  } else if(preset) {
    sources=[C.fromCSV(preset.csv,year,preset.title)];
    if(preset.last)$('limit').value='model';
    update();
  } else demo();
})();
