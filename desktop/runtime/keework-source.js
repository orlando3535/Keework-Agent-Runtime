// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-d82777e0bbca1c318bc8e060

'use strict';

const {randomUUID}=require('node:crypto');
const {fail}=require('./projects');
const {SourceHistory,context,row}=require('./source-history');
const {tools,execute,reason}=require('./source-tools');
const {createInbox}=require('./keework-inbox');
const {steeringAdmission}=require('./scheduling/openclaw-admission');
const {plan,nextBatch,blockedReason,delegate,maxTasks}=require('./keework-children');

const invalid=()=>fail(502,'模型没有提供完整有效的答复或工具调用。');
const textPart=text=>({type:'text',text,state:'done'});
const operationsFor=calls=>calls.map(call=>({
  type:'tool-'+call.function.name,toolName:call.function.name,toolCallId:call.id,
  input:JSON.parse(call.function.arguments),state:'input-available'
}));

// Validate every proposed operation before dispatching any of the batch.
// An unknown tool, a reused call ID or an extra argument rejects the batch.
function validate(run,offered,calls){
  if(!Array.isArray(calls)||!calls.length||calls.length>12)throw invalid();
  return calls.map(({id=randomUUID(),name,input})=>{
    const definition=offered.find(t=>t.function.name===name)?.function.parameters;
    if(!definition||typeof id!=='string'||!/^[\w.-]{1,120}$/.test(id)||run.seen.has(id)||
       !input||typeof input!=='object'||Array.isArray(input)||
       definition.required.some(key=>!Object.hasOwn(input,key)))throw invalid();
    for(const [key,value] of Object.entries(input)){
      if(!Object.hasOwn(definition.properties,key))throw invalid();
      const field=definition.properties[key];
      if(field.type==='integer'){
        if(!Number.isSafeInteger(value)||value<field.minimum||value>(field.maximum??10000000))throw invalid();
      }else if(typeof value!==field.type)throw invalid();
    }
    const args=JSON.stringify(input);
    if(Buffer.byteLength(args)>5*1024*1024)throw invalid();
    const call={id,type:'function',function:{name,arguments:args}};
    if(name==='Task'&&!delegate(call,run,input))throw invalid();
    run.seen.add(id);
    return call;
  });
}

// A stopped turn never waits indefinitely for an uncooperative callback.
// The host receives the same signal and should stop any work it owns.
async function invoke(signal,callback,input){
  signal.throwIfAborted();
  let stop;
  const aborted=new Promise((_,reject)=>{
    stop=()=>reject(signal.reason);
    signal.addEventListener('abort',stop,{once:true});
  });
  try{
    return await Promise.race([Promise.resolve().then(()=>{
      signal.throwIfAborted();
      return callback(input);
    }),aborted]);
  }finally{
    signal.removeEventListener('abort',stop);
  }
}

class SourceRuntime extends SourceHistory {
  constructor(home,{workspace,model,approveWrite,contextBytes}){
    super(home);
    this.workspace=workspace;
    this.model=model;
    this.approveWrite=approveWrite;
    this.budget=contextBytes;
    this.running=new Map();
  }

  directory(id){
    if(!this.threads.has(id))throw fail(404,'找不到会话');
    return this.workspace;
  }

  async prompt(id,{text,teamPlan}){
    const jobs=teamPlan===undefined?null:plan(teamPlan,text);
    if(teamPlan!==undefined&&!jobs)throw fail(400,'分工计划无效，请检查任务和依赖。');
    const turn=await this.begin(id);
    const input=row(id,'user',[textPart(text)]);
    turn.messages.push(input);
    try{
      // Acknowledge only after the user message is durable.
      await turn.persist();
    }catch(error){
      this.active.delete(id);
      throw error;
    }
    const controller=new AbortController(),{signal}=controller;
    const run={
      controller,signal,thread:id,directory:this.workspace,prompt:input.id,
      revision:0,seen:new Set(),delegated:0,teamPlan:jobs,autoTeamStarted:!!jobs,
      steering:steeringAdmission(signal),inbox:createInbox(),approveWrite:this.approveWrite,
      tools:this.approveWrite?['Read','Write','Edit','Task']:['Read','Task'],
      invoke:(callback,input)=>invoke(signal,callback,input)
    };
    this.running.set(id,run);
    run.done=this.finish(run,turn);
    return {id:input.id};
  }

  async finish(run,turn){
    let outcome;
    try{
      const text=await this.generate(run,turn);
      run.signal.throwIfAborted();
      outcome={status:'completed',text};
    }catch{
      outcome={status:run.signal.aborted?'stopped':'error'};
    }
    run.steering.stop();
    turn.outcomes[run.prompt]={...outcome,ended:Date.now()};
    try{
      await turn.persist();
    }catch{
      // Never advertise a completion without a durable receipt.
      return {status:'unconfirmed'};
    }finally{
      this.active.delete(run.thread);
      this.running.delete(run.thread);
    }
    return outcome;
  }

  async steer(id,promptId,text){
    const run=this.running.get(id),turn=this.active.get(id);
    if(!run?.steering.accepting||run.prompt!==promptId||!turn)throw fail(409,'当前任务不接受补充');
    run.revision++;
    const input=row(id,'user',[textPart(text)],{steering:true,steeringState:'queued'});
    turn.messages.push(input);
    run.inbox.steer(input.id,'queued',text);
    turn.steering=turn.persist();
    await turn.steering;
    return {id:input.id};
  }

  async interrupt(id){
    const run=this.running.get(id);
    if(!run||run.steering.closed)return false;
    run.controller.abort();
    await run.done;
    return true;
  }

  async generate(run,turn){
    for(let step=0;step<64;step++){
      run.signal.throwIfAborted();
      await turn.steering;
      for(const input of turn.messages){
        if(input.metadata?.steeringState!=='queued')continue;
        input.metadata.steeringState='delivered';
        run.inbox.steer(input.id,'delivered',input.message.parts[0].text);
      }
      const revision=run.revision;
      const answer=row(run.thread,'assistant',[]);
      const batch=nextBatch(run);
      let calls;
      if(batch.length){
        const planned=batch.map(({job,args})=>({id:job.call=randomUUID(),name:'Task',input:args}));
        calls=validate(run,tools,planned);
      }else{
        const {messages,omitted}=context(turn.messages,run.prompt,this.budget);
        const commit=run.inbox.prepare(messages,omitted>0);
        const blocked=blockedReason(run);
        if(blocked)messages.push({role:'user',content:blocked});
        const offered=tools.filter(t=>run.tools.includes(t.function.name)&&
          (t.function.name!=='Task'||(!run.teamPlan&&run.delegated<maxTasks)));
        const result=await this.request(run,messages,offered);
        if(revision!==run.revision)continue;
        commit();
        if(result.text){
          // Stop admission before writing the terminal answer. A correction
          // arriving after this boundary cannot silently join a finished turn.
          run.steering.stop();
          answer.message.parts.push(textPart(result.text));
          turn.messages.push(answer);
          return result.text;
        }
        calls=result.calls;
      }
      run.signal.throwIfAborted();
      run.inbox.sent(calls,batch.map(item=>item.job));
      const operations=operationsFor(calls);
      answer.message.parts.push(...operations);
      turn.messages.push(answer);
      await turn.persist();
      const apply=async part=>{
        part.executionStartedAt=Date.now();
        try{
          run.signal.throwIfAborted();
          if(revision!==run.revision)throw invalid();
          part.output=part.toolName==='Task'?await this.child(run,turn,part,revision):
            await execute(run,revision,part);
          part.state='output-available';
        }catch(error){
          part.state='output-error';
          part.errorText=reason(error);
        }
        part.executionDurationMs=Date.now()-part.executionStartedAt;
        run.inbox.observe([part]);
      };
      // Workers receive only their assignments. File changes are sequential.
      if(operations.every(p=>p.toolName==='Task')){
        await Promise.all(operations.map(apply));
        await turn.persist();
      }else for(const part of operations){
        await apply(part);
        await turn.persist();
      }
    }
    throw fail(409,'已达到本轮步骤上限');
  }

  async child(run,turn,part,revision){
    const taskId=randomUUID();
    const active=()=>{
      run.signal.throwIfAborted();
      if(run.revision!==revision||!run.tools.includes('Task'))throw invalid();
    };
    // Only explicit Explore assignments can inspect project files. Scheduled
    // analysis waves receive the prompt alone. No worker writes or delegates.
    const explore=part.input.subagent_type==='Explore'&&!run.autoTeamStarted&&run.tools.includes('Read');
    const steps=explore?Math.min(6,part.input.max_steps??6):1;
    const input=row(run.thread,'user',[textPart(part.input.prompt)]);
    const history=[input];
    let reads=0;
    for(let step=0;step<steps;step++){
      active();
      const offered=step+1<steps&&reads<6?tools.filter(t=>t.function.name==='Read'):[];
      const answer=row(run.thread,'assistant',[],{subagentTaskId:taskId});
      const {messages}=context(history,input.id,this.budget);
      const response=await this.request(run,messages,offered,taskId);
      active();
      if(response.text){
        answer.message.parts.push(textPart(response.text));
        turn.children.push(answer);
        return {taskId,status:'completed',result:response.text.slice(0,12000)};
      }
      const readsForStep=operationsFor(response.calls);
      reads+=readsForStep.length;
      if(reads>6||readsForStep.some(p=>p.toolName!=='Read'))throw invalid();
      for(const read of readsForStep){
        active();
        read.executionStartedAt=Date.now();
        try{
          read.output=await execute(run,revision,read);
          read.state='output-available';
        }catch(error){
          read.state='output-error';
          read.errorText=reason(error);
        }
        active();
        read.executionDurationMs=Date.now()-read.executionStartedAt;
      }
      answer.message.parts.push(...readsForStep);
      history.push(answer);
      turn.children.push(answer);
      await turn.persist();
    }
    throw invalid();
  }

  async request(run,messages,offered,taskId){
    const result=structuredClone(await run.invoke(this.model,{
      messages:structuredClone(messages),tools:structuredClone(offered),signal:run.signal,taskId
    }));
    run.signal.throwIfAborted();
    if(result&&typeof result.text==='string'&&result.text.trim()&&result.text.length<=120000&&
        result.calls===undefined)return {text:result.text};
    if(!result||result.text!==undefined)throw invalid();
    return {calls:validate(run,offered,result.calls)};
  }
}

module.exports={SourceRuntime};
