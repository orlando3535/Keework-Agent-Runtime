// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a012e17a453f51886e125958

'use strict';

const {pendingInput}=require('./scheduling/codex-pending-input');

// Per-turn only. The native thread owns the transcript. The summarizer and
// workers are not the parent model and must never advance its read position.
function createInbox(){
  const issued=new Map(),pending=pendingInput();
  function sent(calls,jobs=[]){
    for(const [i,call] of calls.entries()){
      issued.set(call.id,{name:call.function.name,job:jobs[i]});
    }
  }
  function steer(id,state,text){
    const key='user:'+id;
    if(state==='dropped'){pending.drop(key);return;}
    if(typeof text==='string'&&text&&!pending.get(key))pending.set(key,{text});
    if(state==='delivered'&&pending.get(key))pending.get(key).delivered=true;
  }
  function child(context,message){
    // Completion can precede the parent's Task receipt, especially while it
    // compacts. A text report alone never authorizes dependent work.
    const id=context?.parentToolCallId,call=issued.get(id);
    if(call?.name!=='Task'||call.received||message?.role!=='assistant'||!Array.isArray(message.parts))return;
    const result=message.parts.filter(p=>p.type==='text'&&p.state==='done'&&typeof p.text==='string')
      .map(p=>p.text).join('\n').trim().slice(0,1600);
    if(result)pending.set('tool:'+id,{id,report:{tool:'Task',source:call.job?.description,status:'unverified',result}});
  }
  function receipt(id,value,failed=false,native=false){
    const call=issued.get(id);
    if(!call||call.received)return;
    let data=value;
    if(typeof data==='string')try{data=JSON.parse(data);}catch{}
    const task=call.name==='Task';
    const completed=!failed&&(task?
      data?.status==='completed'&&typeof data.result==='string'&&!!data.result.trim():
      (native||data?.exitCode===0)&&!data?.timedOut&&!data?.error&&(!Number.isInteger(data?.exitCode)||data.exitCode===0));
    const report={status:completed?'completed':'unverified'};
    // Never copy raw tool arguments, stdout, private model parts or paths.
    if(task&&completed)report.result=data.result.slice(0,1200);
    if(call.job)call.job.receipt=report;
    call.received=true;
    pending.set('tool:'+id,{id,report:{tool:call.name,source:call.job?.description,...report}});
  }
  function observe(parts){
    for(const part of parts||[]){
      const call=issued.get(part?.toolCallId);
      if(!call||part.type!=='tool-'+call.name&&part.toolName!==call.name)continue;
      if(['output-available','output-error','output-denied'].includes(part.state))
        receipt(part.toolCallId,part.output,part.state!=='output-available',true);
    }
  }
  function collect(messages){
    for(const msg of messages)if(msg.role==='tool')receipt(msg.tool_call_id,msg.content);
  }
  return {sent,steer,child,observe,collect,prepare:pending.prepare};
}
module.exports={createInbox};
