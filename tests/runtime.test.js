// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-b969262541f9cd57f15d2ccd

'use strict';

const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs/promises');
const path=require('node:path');
const os=require('node:os');
const {openWorkspace}=require('../desktop/runtime');

const request=(text='开始',key='once')=>({text,idempotency_key:key});
const call=(name,input,id)=>({name,input,id});
const read=file_path=>call('Read',{file_path});
const write=(file_path,content)=>call('Write',{file_path,content});
const edit=(file_path,old_string,new_string)=>call('Edit',{file_path,old_string,new_string});
const text=value=>({text:value});
const step=(...calls)=>({calls});
function sequence(...replies){
  let index=0;
  return input=>{
    const reply=replies[index++];
    return typeof reply==='function'?reply(input):reply;
  };
}

async function fixture(t,model,approveWrite){
  const root=await fs.mkdtemp(path.join(os.tmpdir(),'kw-runtime-'));
  t.after(()=>fs.rm(root,{recursive:true,force:true,maxRetries:4}));
  const workspace=path.join(root,'work'),state=path.join(root,'state');
  await fs.mkdir(workspace);
  const options={workspace,state,model,approveWrite};
  const agent=await openWorkspace(options);
  const {id}=await agent.createSession();
  const file=name=>path.join(workspace,name);
  return {agent,id,workspace,root,options,file,run:body=>agent.run(id,body||request())};
}

test('concurrent retries and restart reuse the original durable result',async t=>{
  let calls=0;
  const {agent,id,options,run}=await fixture(t,()=>{calls++;return text('完成');});
  const [first,second]=await Promise.all([run(),run()]);
  assert.deepEqual(first,second);
  assert.equal(first.status,'completed');
  assert.equal(first.text,'完成');
  const restored=await openWorkspace(options);
  assert.deepEqual(await restored.run(id,request()),first);
  await assert.rejects(restored.run(id,request('内容变化')),{status:409});
  assert.deepEqual(restored.listSessions().map(s=>s.id),[id]);
  assert.equal(calls,1);
  const other=await agent.createSession();
  assert.notEqual((await agent.run(other.id,request())).id,first.id);
  assert.equal(calls,2);
});

test('admission, completion and ordered interruption are independent',async t=>{
  const started=Promise.withResolvers();
  const {agent,id}=await fixture(t,sequence(({signal})=>{
    started.resolve(signal);
    return new Promise(()=>{});
  },text('下一轮')));
  const receipt=await agent.submit(id,request());
  const signal=await started.promise;
  assert.equal(signal.aborted,false);
  const waiting=agent.wait(id,receipt.id);
  const stop=agent.interrupt(id);
  const next=agent.run(id,request('继续','next'));
  assert.equal(await stop,true);
  assert.equal(signal.aborted,true);
  assert.equal((await waiting).status,'stopped');
  assert.equal((await next).text,'下一轮');
  assert.equal(await agent.interrupt(id),false);
  assert.equal((await agent.run(id,request())).status,'stopped');
});

test('steering invalidates pending write approval and binds the correction to the same prompt',async t=>{
  const asked=Promise.withResolvers(),approval=Promise.withResolvers();
  const model=sequence(step(write('old.txt','旧内容')),({messages})=>text(messages.at(-1).content));
  const {agent,id,file}=await fixture(t,model,()=>{asked.resolve();return approval.promise;});
  const receipt=await agent.submit(id,request());
  await asked.promise;
  await assert.rejects(agent.submit(id,{...request('撤销','wrong'),steer:true,promptId:'other'}),{status:409});
  await agent.submit(id,{...request('只读核对','steer'),steer:true,promptId:receipt.id});
  approval.resolve(true);
  const result=await agent.wait(id,receipt.id);
  assert.equal(result.text,'只读核对');
  assert.equal(result.steps[0].status,'error');
  assert.deepEqual(result.files,[]);
  await assert.rejects(fs.stat(file('old.txt')),{code:'ENOENT'});
});

test('default tools are read-only and an unoffered write rejects the batch',async t=>{
  let names;
  const {run,file}=await fixture(t,({tools})=>{
    names=tools.map(item=>item.function.name);
    return step(write('unapproved.txt','no'));
  });
  assert.equal((await run()).status,'error');
  assert.deepEqual(names,['Read','Task']);
  await assert.rejects(fs.stat(file('unapproved.txt')),{code:'ENOENT'});
});

test('preflight rejects a whole batch before approval for unknown tools, arguments and duplicate IDs',async t=>{
  let approvals=0;
  const first=write('report.txt','ok');
  const {run}=await fixture(t,sequence(
    step(first,call('Unknown',{})),
    step(first,call('Read',{file_path:'ok.txt',unexpected:true})),
    step({...first,id:'same'},{...first,id:'same'})
  ),()=>{approvals++;return true;});
  for(const key of ['a','b','c'])assert.equal((await run(request('检查',key))).status,'error');
  assert.equal(approvals,0);
});

test('read, create and exact edit return only verified writes in this turn',async t=>{
  const proposals=[];
  const model=sequence(
    step(write('out/demo.txt','one\ntwo\n'),edit('out/demo.txt','two','three')),
    step(call('Read',{file_path:'out/demo.txt',offset:2,limit:1})),
    ({messages})=>text(messages.at(-1).content),
    step(write('out/demo.txt','overwrite')),
    text('核对已有文件')
  );
  const {run,file}=await fixture(t,model,item=>{proposals.push(item);return true;});
  const result=await run();
  assert.equal(result.text,'three');
  assert.deepEqual(result.files,[{path:'out/demo.txt',bytes:10}]);
  assert.deepEqual(result.steps.map(s=>s.name),['Write','Edit','Read']);
  assert.equal(proposals[1].previous,'one\ntwo\n');
  assert.equal(proposals[1].content,'one\nthree\n');
  const retry=await run(request('下一轮','new'));
  assert.deepEqual(retry.files,[]);
  assert.equal(retry.steps[0].status,'error');
  assert.equal(await fs.readFile(file('out/demo.txt'),'utf8'),'one\nthree\n');
});

test('write requires true and file changes during edit approval prevent replacement',async t=>{
  const {run,file}=await fixture(t,sequence(
    step(write('skip.txt','skip'),edit('source.md','one','two')),text('停止')
  ),async item=>{
    if(item.operation==='Write')return 'yes';
    await fs.writeFile(file('source.md'),'changed');
    return true;
  });
  await fs.writeFile(file('source.md'),'one');
  const result=await run();
  assert.deepEqual(result.steps.map(s=>s.status),['error','error']);
  assert.equal(await fs.readFile(file('source.md'),'utf8'),'changed');
  await assert.rejects(fs.stat(file('skip.txt')),{code:'ENOENT'});
});

test('workspace rejects traversal, aliases, linked files and sensitive paths before approval',async t=>{
  let approvals=0;
  const {root,run,file}=await fixture(t,sequence(
    step(write('../escape.txt','bad'),read('shortcut/other.txt'),read('linked.txt'),
      write('shortcut/bad.txt','bad'),read('.env'),write('credentials.txt','bad'),
      write('a\\b.txt','bad'),read('CON.txt'),read('notes.txt:stream')),
    text('访问受限')
  ),()=>{approvals++;return true;});
  await fs.writeFile(path.join(root,'other.txt'),'outside');
  await fs.link(path.join(root,'other.txt'),file('linked.txt'));
  await fs.symlink(root,file('shortcut'),process.platform==='win32'?'junction':'dir');
  const result=await run();
  assert.equal(result.steps.length,9);
  assert.ok(result.steps.every(item=>item.status==='error'));
  assert.equal(approvals,0);
});

test('independent state roots and workspace identity are enforced',async t=>{
  const {workspace,root,options,id}=await fixture(t,()=>text('ok'));
  for(const state of [workspace,path.join(workspace,'state'),root])
    await assert.rejects(openWorkspace({...options,state}),{status:400});
  const sibling=path.join(root,'sibling');
  await fs.mkdir(sibling);
  const other=await openWorkspace({...options,workspace:sibling});
  await assert.rejects(other.submit(id,request()),{status:404});
});

test('an interrupted persisted operation is unconfirmed and cannot run again under the same key',async t=>{
  let calls=0;
  const {run,options,id}=await fixture(t,()=>{calls++;return text('done');});
  const receipt=await run();
  const [scope]=await fs.readdir(options.state);
  const file=path.join(options.state,scope,'history',id+'.messages');
  const record=JSON.parse(await fs.readFile(file,'utf8'));
  delete record.outcomes[receipt.id];
  record.messages[1].message.parts=[{type:'tool-Write',toolName:'Write',state:'input-available'}];
  await fs.writeFile(file,JSON.stringify(record));
  const restored=await openWorkspace(options);
  const replay=await restored.run(id,request());
  assert.equal(replay.status,'unconfirmed');
  assert.equal(replay.steps[0].status,'error');
  assert.equal(calls,1);
});

test('Explore may read, but cannot inherit writing or delegate again',async t=>{
  const offered=[];
  const model=sequence(
    step(call('Task',{description:'检查说明',prompt:'读取文件',subagent_type:'Explore'})),
    ({tools})=>{offered.push(tools.map(t=>t.function.name));return step(read('guide.md'));},
    ({messages})=>text(messages.at(-1).content),
    ({messages})=>text(JSON.parse(messages.at(-1).content).result)
  );
  const {agent,id,run,file}=await fixture(t,model,()=>true);
  await fs.writeFile(file('guide.md'),'已核对');
  assert.equal((await run()).text,'已核对');
  assert.deepEqual(offered,[['Read']]);
  assert.equal((await agent.history(id)).children.length,2);
});

test('scheduled workers receive confirmed dependencies only and no tools',async t=>{
  const calls=[];
  const {run}=await fixture(t,({messages,tools,taskId})=>{
    if(!taskId)return text('汇总完成');
    calls.push({tools,content:messages[0].content});
    return text('已取得依据');
  });
  const job=(id,dependsOn=[])=>({id,dependsOn,role:'Plan',title:id+'任务',scope:id+'范围',check:'确认依据'});
  const teamPlan=[job('B',['A']),job('A')];
  const result=await run({...request(),teamPlan});
  assert.equal(result.text,'汇总完成');
  assert.equal(calls.length,2);
  assert.ok(calls.every(c=>!c.tools.length));
  assert.doesNotMatch(calls[0].content,/已取得依据/);
  assert.match(calls[1].content,/已取得依据/);
  await assert.rejects(run({...request('检查','cycle'),teamPlan:[job('A',['B']),job('B',['A'])]}),{status:400});
});
