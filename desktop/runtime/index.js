// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-95e2e41994da0204541b74c0

'use strict';

const fs=require('node:fs/promises');
const path=require('node:path');
const {createHash}=require('node:crypto');
const {Projects,inside,fail}=require('./projects');
const {projectContext}=require('./project-context');
const {Sessions}=require('./sessions');
const {SourceRuntime}=require('./keework-source');
const {taskResult}=require('./outputs');

function localDirectory(value){
  return typeof value==='string'&&path.isAbsolute(value)&&!/^[/\\]{2}/.test(value)&&
    path.resolve(value)!==path.parse(value).root;
}

async function openWorkspace({workspace,state,model,approveWrite,contextBytes=131072}={}){
  if(typeof model!=='function'||(approveWrite!==undefined&&typeof approveWrite!=='function'))
    throw fail(400,'请传入模型函数，写入审批可选');
  if(!Number.isSafeInteger(contextBytes)||contextBytes<8192||contextBytes>16*1024*1024)
    throw fail(400,'上下文预算应为 8 KiB 到 16 MiB');
  if(!localDirectory(workspace)||!localDirectory(state))
    throw fail(400,'请选择两个独立的本地绝对目录');
  const projects=await Projects.open([workspace]);
  const root=await projects.directory();
  const home=path.resolve(state);
  if(!localDirectory(root)||inside(root,home)||inside(home,root))throw fail(400,'状态目录与工作区不得重叠');
  // Reject redirects into the workspace even when the state directory is new.
  const parent=await fs.realpath(path.dirname(home));
  if(inside(root,parent))throw fail(400,'状态目录与工作区不得重叠');
  await fs.mkdir(home,{recursive:true,mode:0o700});
  const real=await fs.realpath(home);
  if(inside(root,real)||inside(real,root))throw fail(400,'状态目录与工作区不得重叠');
  const dir=path.join(real,createHash('sha256').update(root).digest('hex'));
  await fs.mkdir(dir,{recursive:true,mode:0o700});
  if(await fs.realpath(dir)!==dir)throw fail(400,'状态目录必须为本机独立目录');
  const runtime=new SourceRuntime(dir,{workspace:root,model,approveWrite,contextBytes});
  await runtime.open();
  const sessions=new Sessions(runtime,projects,dir);
  const submit=(id,body)=>sessions.prompt(id,body);
  async function wait(id,promptId){
    await sessions.check(id);
    const run=runtime.running.get(id);
    if(run?.prompt===promptId)await run.done;
    return taskResult(await runtime.load(id),promptId);
  }
  return {
    createSession:()=>sessions.create(root),
    listSessions:()=>structuredClone([...runtime.threads.values()]),
    submit,wait,
    async run(id,body){
      if(body?.steer)throw fail(400,'请通过 submit 发送补充要求');
      const receipt=await submit(id,body);
      return wait(id,receipt.id);
    },
    interrupt:id=>sessions.interrupt(id),
    async history(id){
      await sessions.check(id);
      const {messages,children}=await runtime.load(id);
      return structuredClone({messages,children});
    }
  };
}

module.exports={
  openWorkspace,Projects,projectContext,
  provenance:require('../../provenance.json')
};
