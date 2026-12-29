// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-ebc0483670bbc840b9a22750

'use strict';

const {mkdtemp,mkdir,writeFile,readFile,rm}=require('node:fs/promises');
const {tmpdir}=require('node:os');
const {join}=require('node:path');
const {openWorkspace}=require('../desktop/runtime');

// A deterministic local model for demonstrating the full tool loop.
function model({messages}){
  const latest=messages.at(-1);
  if(latest.role==='user')return {calls:[{name:'Read',input:{file_path:'notes.txt'}}]};
  if(latest.tool_call_id&&latest.content==='三个测试通过'){
    return {calls:[{name:'Write',input:{file_path:'report.md',content:'# 检查结果\n\n'+latest.content+'\n'}}]};
  }
  if(JSON.parse(latest.content).verified!==true)throw Error('未收到写入回执');
  return {text:'已根据 notes.txt 生成 report.md。'};
}

async function main(){
  const root=await mkdtemp(join(tmpdir(),'keework-demo-'));
  try{
    const workspace=join(root,'project');
    await mkdir(workspace);
    await writeFile(join(workspace,'notes.txt'),'三个测试通过');
    const agent=await openWorkspace({
      workspace,state:join(root,'state'),model,
      approveWrite:({path,operation})=>operation==='Write'&&path==='report.md'
    });
    const session=await agent.createSession();
    const input={text:'读取 notes.txt，编写一份检查报告。',idempotency_key:'example-1'};
    const result=await agent.run(session.id,input);
    if(result.status!=='completed')throw Error('任务未完成');
    console.log(result.text);
    console.log(await readFile(join(workspace,'report.md'),'utf8'));
    const replay=await agent.run(session.id,input);
    console.log('重复提交复用回执',replay.id===result.id);
  }finally{
    await rm(root,{recursive:true,force:true,maxRetries:3});
  }
}

main().catch(error=>{console.error(error.message);process.exitCode=1;});
