// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-78f4a277535949f0abad88bc

'use strict';

const test=require('node:test');
const assert=require('node:assert/strict');
const {createInbox}=require('../desktop/runtime/keework-inbox');
const {plan,nextBatch,blocked,blockedReason}=require('../desktop/runtime/keework-children');
const {steeringAdmission}=require('../desktop/runtime/scheduling/openclaw-admission');
const call=(id,name='Task')=>({id,function:{name}});
const reply=(id,result,status='completed')=>({role:'tool',tool_call_id:id,content:JSON.stringify({status,result})});
const design=(id,dependsOn=[])=>({id,role:'Plan',title:id+'子任务',scope:id+'负责范围',check:'给出明确依据',dependsOn});

function fixture(){
  const controller=new AbortController();
  return {controller,signal:controller.signal,tools:['Task'],inbox:createInbox(),revision:0};
}

test('a failed, missing or cancelled prerequisite blocks only its descendants',()=>{
  for(const status of ['failed','cancelled','pending','missing','empty']){
    const run=fixture();
    run.teamPlan=plan([design('D',['B']),design('A'),design('B'),design('C',['A'])],'分工');
    const batch=nextBatch(run);
    assert.deepEqual(batch.map(x=>x.job.id),['A','B']);
    const calls=batch.map(({job})=>call(job.call=job.id));
    run.inbox.sent(calls,batch.map(x=>x.job));
    run.autoTeamStarted=true;
    run.inbox.collect([reply('A','FIRST'),reply('other','UNKNOWN')]);
    if(status!=='missing')run.inbox.collect([status==='empty'?reply('B',''):reply('B','UNTRUSTED',status)]);
    const next=nextBatch(run);
    assert.deepEqual(next.map(x=>x.job.id),['C']);
    assert.match(next[0].args.prompt,/FIRST/);
    assert.doesNotMatch(next[0].args.prompt,/UNTRUSTED|UNKNOWN/);
    next[0].job.call='C';
    assert.deepEqual(nextBatch(run),[]);
    assert.deepEqual(blocked(run),['D子任务']);
    assert.match(blockedReason(run),/第 1 项受阻/);
  }
});

test('a correction, cancelled approval, stop or scope change prevents pending dispatch',()=>{
  for(const change of ['revision','denied','stopping','closing','failed','abort','disabled']){
    const run=fixture();
    run.teamPlan=plan([design('A'),design('B',['A'])],'分析');
    if(change==='abort')run.controller.abort();
    else if(change==='disabled')run.tools=[];
    else run[change]=true;
    assert.deepEqual(nextBatch(run),[]);
  }
});

test('reject duplicate, cyclic, self and missing prerequisite edges',()=>{
  for(const jobs of [
    [design('A'),design('a')],
    [design('A',['B']),design('B',['A'])],
    [design('A',['A']),design('B')],
    [design('A',['C']),design('B')],
    [design('A',['B','B']),design('B'),design('C')]
  ])assert.equal(plan(jobs,'规划'),undefined);
});

test('compaction keeps unread receipts and corrections in order, without copying raw tool output',()=>{
  const {inbox}=fixture();
  inbox.sent([call('old'),call('child'),call('write','Write')]);
  const first=[reply('old','ALREADY_READ')];
  inbox.collect(first);
  const consumeFirst=inbox.prepare(first,false);
  inbox.child({parentToolCallId:'child'},{role:'assistant',parts:[{type:'text',state:'done',text:'PREVIEW'}]});
  inbox.steer('s1','queued','先核对');
  inbox.steer('s1','delivered','先核对');
  inbox.steer('s2','dropped','DROPPED');
  inbox.observe([
    {type:'tool-Task',toolCallId:'child',state:'output-available',output:{status:'completed',result:'REPORT'}},
    {type:'tool-Write',toolCallId:'write',state:'output-available',input:{content:'RAW'},output:'RAW'}
  ]);
  consumeFirst();
  const body=[{role:'system',content:'summary'},{role:'user',content:[{type:'text',text:'先核对'}]}];
  const commit=inbox.prepare(body,true);
  assert.equal(body.length,4);
  assert.match(body[1].content,/REPORT/);
  assert.equal(body[2].content[0].text,'先核对');
  assert.match(body[3].content,/Write/);
  assert.doesNotMatch(JSON.stringify(body),/DROPPED|RAW|ALREADY_READ|PREVIEW/);
  inbox.steer('s3','delivered','换成草稿');
  commit();
  const next=[];
  inbox.prepare(next,true)();
  assert.deepEqual(next,[{role:'user',content:'换成草稿'}]);
  const again=[];
  inbox.prepare(again,true)();
  assert.deepEqual(again,[]);
});

test('cancelled steering cannot be reopened',()=>{
  const controller=new AbortController();
  const admission=steeringAdmission(controller.signal);
  admission.accepting=false;
  assert.equal(admission.accepting,false);
  admission.accepting=true;
  assert.equal(admission.accepting,true);
  controller.abort();
  admission.accepting=true;
  assert.equal(admission.closed,true);
  assert.equal(admission.closedSignal.aborted,true);
});
