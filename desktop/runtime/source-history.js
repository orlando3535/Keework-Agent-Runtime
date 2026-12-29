// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-cdd0e7f18c507fb85383fbec

'use strict';

const {randomUUID}=require('node:crypto');
const fs=require('node:fs/promises');
const path=require('node:path');
const {fail}=require('./projects');

const missing=()=>fail(404,'本机未找到这个任务。');
const now=()=>new Date().toISOString();
async function save(file,value){
  const tmp=file+'.'+randomUUID()+'.tmp';
  const handle=await fs.open(tmp,'wx',0o600);
  try{
    try{await handle.writeFile(JSON.stringify(value));await handle.sync();}finally{await handle.close();}
    await fs.rename(tmp,file);
  }finally{await fs.rm(tmp,{force:true});}
}

// Each state directory is scoped to one workspace.
// Read small headers on startup and fetch the conversation only when opened.
// Never try to replay operations if the process died before a receipt arrived.
class SourceHistory {
  constructor(home){
    this.dir=path.join(home,'history');
    this.threads=new Map();
    this.active=new Map();
  }
  file(id,extension){return path.join(this.dir,id+'.'+extension);}
  async open(){
    await fs.mkdir(this.dir,{recursive:true,mode:0o700});
    for(const file of await fs.readdir(this.dir)){
      const m=/^([a-f0-9-]{36})\.thread$/.exec(file);
      if(!m)continue;
      const data=JSON.parse(await fs.readFile(path.join(this.dir,file),'utf8'));
      if(data.id!==m[1])throw fail(409,'会话标识与记录不一致。');
      this.threads.set(data.id,data);
    }
  }
  async create(){
    const record={id:randomUUID(),createdAt:now(),updatedAt:now()};
    await save(this.file(record.id,'thread'),record);
    this.threads.set(record.id,record);
    return record;
  }
  async load(id){
    if(!this.threads.has(id))throw missing();
    const active=this.active.get(id);
    if(active)return active;
    const file=this.file(id,'messages');
    const contents=await fs.readFile(file,'utf8').catch(err=>{if(err.code!=='ENOENT')throw err;});
    const {messages=[],children=[],outcomes={}}=contents===undefined?{}:JSON.parse(contents);
    for(const item of messages)for(const p of item.message.parts){
      if(p.state==='input-available'){
        p.state='output-error';
        p.errorText='Unconfirmed result after interruption. Verify before continuing.';
      }
    }
    return {messages,children,outcomes};
  }
  async begin(id){
    const state=await this.load(id);
    if(this.active.has(id))throw fail(409,'此会话仍在运行。');
    let saving=Promise.resolve();
    state.persist=()=>saving=saving.then(async()=>{
      const header=this.threads.get(id);
      header.updatedAt=now();
      await save(this.file(id,'messages'),{messages:state.messages,children:state.children,outcomes:state.outcomes});
      await save(this.file(id,'thread'),header);
    });
    this.active.set(id,state);
    return state;
  }
}

function row(threadId,role,parts,metadata){
  return {threadId,id:randomUUID(),createdAt:now(),message:{role,parts},metadata};
}

function messagesFor(entry){
  const {role,parts}=entry.message;
  if(role==='user'){
    const content=parts.map(p=>({type:'text',text:p.text}));
    return [{role,content:content.length===1&&content[0].type==='text'?content[0].text:content}];
  }
  const text=parts.filter(p=>p.type==='text').map(p=>p.text).join('');
  const calls=parts.filter(p=>p.type.startsWith('tool-'));
  if(!calls.length)return text?[{role,content:text}]:[];
  const tool_calls=calls.map(p=>({type:'function',id:p.toolCallId,
    function:{name:p.toolName,arguments:JSON.stringify(p.input)}}));
  return [{role,content:text||null,tool_calls},
    ...calls.map(p=>({role:'tool',tool_call_id:p.toolCallId,
      content:p.state==='output-available'?
        (typeof p.output==='string'?p.output:JSON.stringify(p.output)):
        JSON.stringify({error:p.errorText||'No confirmed result. Verify before continuing.'})}))];
}

// Limit only the model input, never the stored conversation. Preserve an
// assistant's calls and matching outputs together as one atomic group.
function context(rows,prompt,budget){
  const current=rows.findIndex(r=>r.id===prompt),groups=[];
  if(current<0)throw missing();
  let used=0,start=rows.length;
  while(start){
    const block=messagesFor(rows[start-1]);
    const cost=Buffer.byteLength(JSON.stringify(block));
    if(used+cost>budget&&groups.length)break;
    groups.push(block);used+=cost;start--;
  }
  // Drop a partial older turn rather than presenting its answer as a
  // response to the wrong task. Preserve current user corrections even
  // when a long tool result alone exhausts the budget.
  while(start<current&&(rows[start].message.role!=='user'||rows[start].metadata?.steering)){
    groups.pop();start++;
  }
  let omitted=start;
  if(start>current)for(let i=start-1;i>=current;i--){
    if(rows[i].message.role==='user'){groups.push(messagesFor(rows[i]));omitted--;}
  }
  const messages=groups.reverse().flat();
  if(omitted)messages.unshift({role:'user',content:'[历史记录已缩短，部分旧步骤不可见。请先核对已有成果，避免重复操作。]'});
  return {messages,omitted};
}
module.exports={SourceHistory,context,row};
