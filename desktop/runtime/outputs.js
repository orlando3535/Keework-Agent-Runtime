// Keework Framework 1.0.0 | LicenseRef-Keework-Framework-1.0 | KW-FW-f2787c391161b3b19c1dc849

'use strict';

const {fail}=require('./projects');

// A task owns only its own turns. Steering messages do not open another turn.
function taskResult(turn,promptId){
  const start=turn.messages.findIndex(item=>item.id===promptId&&item.message.role==='user'&&!item.metadata?.steering);
  if(start<0)throw fail(404,'找不到任务回执');
  const files=new Map(),steps=[];
  for(const entry of turn.messages.slice(start+1)){
    if(entry.message.role==='user'&&!entry.metadata?.steering)break;
    for(const part of entry.message.parts){
      if(!part.type.startsWith('tool-'))continue;
      const completed=part.state==='output-available';
      const step={name:part.toolName,id:part.toolCallId,status:completed?'completed':'error'};
      if(!completed)step.error=part.errorText||'Unconfirmed result';
      steps.push(step);
      if(completed&&['Write','Edit'].includes(part.toolName)&&part.output?.verified===true){
        const {path,bytes}=part.output;
        files.set(path,{path,bytes});
      }
    }
  }
  const outcome=turn.outcomes[promptId]||{status:'unconfirmed'};
  return {id:promptId,...outcome,files:[...files.values()],steps};
}

module.exports={taskResult};
