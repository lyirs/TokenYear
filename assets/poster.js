/* One canvas is shared by the preview and the downloaded PNG. */
(function () {
  'use strict';
  const C = window.TokenCore;
  const textFont = '"Segoe UI Variable Text","Segoe UI","Helvetica Neue",sans-serif';
  const displayFont = '"Segoe UI Variable Display","Segoe UI", "Helvetica Neue",sans-serif';
  const layout = {w:1080, pad:68, top:379, row:76};
  const ink='#eef1f7', dim='#a4acb9';
  const font = (size,weight=450,face=textFont) => weight + ' '+ size + 'px ' + face;

  function draw(canvas, config) {
    const {w,pad,top,row} = layout;
    const {year,items,total,limit,unit,colors} = config;
    const g=canvas.getContext('2d',{alpha:false});
    const rows=[];
    let y=top;
    function fit(value,size,weight,space,face=textFont,minimum=18) {
      g.font=font(size,weight,face);
      const measured=g.measureText(value).width;
      const chosen=Math.min(size,Math.max(minimum,Math.floor(size*space/Math.max(1,measured))));
      g.font=font(chosen,weight,face);
      return chosen;
    }
    for(const entry of items.slice(0,limit)) {
      const label=C.display(entry.model);
      const amount=C.number(entry.tokens);
      const nsize=fit(amount,44,450,535,displayFont);
      const room=w-2*pad-41-g.measureText(amount).width;
      const size=fit(label,43,500,room,textFont,34);
      const lines=[''];
      for (const c of label) {
        const last=lines.length-1;
        if(g.measureText(lines[last]+c).width>room) lines.push(c);
        else lines[last]+=c;
      }
      const height=row+45*(lines.length-1);
      if (y+height>15500) break;
      rows.push({lines,amount,size,nsize,y,height,color:colors[C.family(entry.model)]});
      y+=height;
    }
    const more=rows.length<items.length;
    const height=y+(more?83:0)+44;
    const scale=Math.min(2,Math.floor(16380/height),Math.max(1,Math.floor(Math.sqrt(16000000/(w*height)))));
    canvas.width=w*scale;
    canvas.height=height*scale;
    g.scale(scale,scale);
    g.fillStyle='#0c0e12';
    g.fillRect(0,0,w,height);
    function line(pos,stroke='#262a32',weight=1) {
      g.fillStyle=stroke;
      g.fillRect(pad,pos,w-pad*2,weight);
    }
    function text(t,x,center,size,weight,color=ink,align='left',face=textFont) {
      g.font=font(size,weight,face);g.fillStyle=color;g.textAlign=align;
      g.textBaseline='alphabetic';
      const box=g.measureText('H0');
      g.fillText(t,x,center+(box.actualBoundingBoxAscent-box.actualBoundingBoxDescent)/2);
    }
    text(year+' Token Usage',pad-2,91,49,610);
    const [digits,suffix]=C.headline(total,unit);
    const headline=digits+suffix;
    const size=fit(headline,154,665,w-pad*2,displayFont,21);
    text(headline,pad-6,218,size,665,'#f9fafc','left',displayFont);
    text('Model',pad,334,35,500,dim);
    text('Tokens',w-pad,334,35,500,dim,'right');
    line(top,'#525a67',1.7);
    for(const r of rows) {
      r.lines.forEach((s,i)=>text(s,pad,r.y+row*.5+i*45,r.size,500,r.color));
      text(r.amount,w-pad,r.y+r.height*.5,r.nsize,450,ink,'right',displayFont);
      line(r.y+r.height);
    }
    if(more) {
      g.fillStyle=dim;
      for(const x of [w/2-22,w/2,w/2+22]) {
        g.beginPath();g.arc(x,y+47,4.6,0,Math.PI*2);g.fill();
      }
    }
    canvas.setAttribute('aria-label',year+' token usage, '+C.number(total)+
      (total===1n?' token':' tokens')+', showing '+rows.length+' of '+items.length+
      (items.length===1?' model':' models'));
    return rows.length;
  }
  window.drawPoster=draw;
})();
