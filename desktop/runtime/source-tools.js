// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-effb2074cac03f5d540368ef

'use strict';

// Only validated complete calls can reach the executor. Model text is data.
const fs=require('node:fs/promises');
const path=require('node:path');
const {randomUUID}=require('node:crypto');
const {allowedSegment}=require('./project-context');
const {schema:task}=require('./keework-children');
const {inside}=require('./projects');

const string={type:'string'},flag={type:'boolean'},count={type:'integer',minimum:1};
function schema(name,description,properties,required){
  return {type:'function',function:{name,description,parameters:{type:'object',additionalProperties:false,properties,required}}};
}
const tools=[
  schema('Read','Read a UTF-8 project file. Offset and limit use lines starting at 1.',
    {file_path:string,offset:count,limit:count},['file_path']),
  schema('Write','Create a new UTF-8 project file. Does not overwrite existing files. For changes use Edit.',
    {file_path:string,content:string,create_directories:flag},['file_path','content']),
  schema('Edit','Replace one exact match in an existing UTF-8 file. For ambiguous matches add context or request replace_all.',
    {file_path:string,old_string:string,new_string:string,replace_all:flag},['file_path','old_string','new_string']),
  task
];
const maximum=4*1024*1024;
const invalid=()=>new Error('Invalid input for tool');
const checkedErrors=new Set(['ENOENT','EPERM','EACCES','EISDIR','ENOTDIR','EEXIST','ENOSPC','ETIMEDOUT']);
const safeMessage=Symbol('tool error');
function reason(e){
  if(checkedErrors.has(e?.code))return e.code==='EEXIST'?'File exists. Read it first and use Edit.':e.code;
  if(e?.[safeMessage])return e[safeMessage];
  return 'Could not complete this operation. Verify the file and permission before retrying.';
}
function denied(message){
  throw Object.assign(new Error(message),{[safeMessage]:message});
}
function check(run,revision,name){
  run.signal.throwIfAborted();
  if(run.revision!==revision||run.stopping||run.closing||!run.tools.includes(name)||
     (name!=='Read' && typeof run.approveWrite!=='function'))denied('Permission denied');
}

// Revalidate existing ancestors at each boundary. Missing descendants are
// valid only for a new file, and are checked again after directory creation.
async function fileName(run,relative){
  const root=run.directory;
  if(typeof relative!=='string'||!relative||relative.length>512||path.isAbsolute(relative)||
      await fs.realpath(root)!==root)denied('Permission denied');
  const parts=relative.split('/');
  if(parts.length>24||parts.some(p=>!allowedSegment(p)||
      /^(?:nul|aux|con|prn|(?:lpt|com)[0-9¹²³])(?:[ .]|$)/i.test(p)))denied('Invalid file name');
  let file=root;
  for(const [i,part] of parts.entries()){
    file=path.join(file,part);
    if(!inside(root,file))denied('Permission denied');
    const stat=await fs.lstat(file).catch(error=>{
      if(error.code!=='ENOENT')throw error;
    });
    if(!stat)continue;
    if(stat.isSymbolicLink()||path.relative(file,await fs.realpath(file))||
       (i<parts.length-1?!stat.isDirectory():!stat.isFile()||stat.nlink!==1))
      denied('Permission denied');
  }
  return file;
}
async function read(file){
  const stat=await fs.lstat(file);
  if(!stat.isFile()||stat.isSymbolicLink()||stat.nlink!==1)denied('Target path is not a file');
  if(stat.size>maximum)denied('File over 4 MiB. Select a smaller text file.');
  const handle=await fs.open(file,'r');
  try{
    const current=await handle.stat();
    if(current.ino!==stat.ino||current.dev!==stat.dev||current.size!==stat.size)denied('File changed. Read again.');
    const bytes=Buffer.alloc(stat.size+1);
    const {bytesRead}=await handle.read(bytes,0,bytes.length,0);
    if(bytesRead!==stat.size)denied('File changed. Read again.');
    const data=bytes.subarray(0,bytesRead);
    if(data.includes(0)||!require('node:buffer').isUtf8(data))denied('Not a UTF-8 text file.');
    return data.toString('utf8');
  }finally{await handle.close();}
}

async function fileTool(run,revision,name,args){
  const file=await fileName(run,args.file_path);
  check(run,revision,name);
  let previous,content;
  if(name==='Write'){
    content=args.content;
    if(typeof content!=='string'||(args.create_directories!==undefined&&typeof args.create_directories!=='boolean'))throw invalid();
  }else{
    previous=await read(file);
    if(name==='Read'){
      const {offset=1,limit=2000}=args;
      if(!Number.isSafeInteger(offset)||offset<1||!Number.isSafeInteger(limit)||limit<1)throw invalid();
      const from=Math.max(0,offset-1);
      const slice=previous.split('\n',from+limit+1).slice(from,from+limit).join('\n');
      return slice.length>60000?slice.slice(0,60000)+'\n[Output truncated. Read a smaller range.]':slice;
    }
    const {old_string:old,new_string:replacement,replace_all:all=false}=args;
    if(name!=='Edit'||typeof old!=='string'||!old||typeof replacement!=='string'||typeof all!=='boolean')throw invalid();
    const at=previous.indexOf(old);
    if(at<0)denied('Text not found. Read the current file before editing.');
    if(!all&&previous.indexOf(old,at+old.length)>=0)denied('Multiple matches. Include more surrounding text.');
    let size=Buffer.byteLength(previous);
    const delta=Buffer.byteLength(replacement)-Buffer.byteLength(old);
    for(let i=at;i!==-1;i=previous.indexOf(old,i+old.length)){
      size+=delta;
      if(size>maximum)denied('Edit would exceed the 4 MiB limit.');
    }
    content=previous.replaceAll(old,()=>replacement);
  }
  // JSON can carry a lone surrogate that UTF-8 encoding silently replaces.
  // Reject it and NULs before touching the destination, including its parent.
  if(/[\u0000\uD800-\uDFFF]/u.test(content))denied('Expected a valid UTF-8 text file without NUL characters.');
  if(Buffer.byteLength(content)>maximum)denied('Write exceeds the 4 MiB limit.');
  check(run,revision,name);
  const approved=await run.invoke(run.approveWrite,{
    path:args.file_path, operation:name, previous, content, signal:run.signal
  });
  if(approved!==true)denied('Permission denied');
  check(run,revision,name);
  await fileName(run,args.file_path);
  if(name==='Write'&&args.create_directories!==false)await fs.mkdir(path.dirname(file),{recursive:true});
  await fileName(run,args.file_path);
  check(run,revision,name);
  // Keep edits atomic. Hard-link a fresh staging file to publish new files
  // exclusively, so an existing file is never replaced by a Write operation.
  const tmp=path.join(path.dirname(file),'.keework-'+randomUUID()+'.tmp');
  const staged=await fs.open(tmp,'wx',0o600);
  try{
    try{await staged.writeFile(content,'utf8');await staged.sync();}finally{await staged.close();}
    if(await read(tmp)!==content)denied('Staged content could not be verified. The destination was not changed.');
    await fileName(run,args.file_path);
    if(previous!==undefined&&await read(file)!==previous)denied('File changed. Read before editing.');
    check(run,revision,name);
    if(previous===undefined){
      try{await fs.link(tmp,file);}catch(error){
        // FAT/exFAT do not support hard links. Retain exclusive creation.
        if(!['ENOSYS','EOPNOTSUPP','ENOTSUP','EPERM','EINVAL'].includes(error.code))throw error;
        check(run,revision,name);
        await fs.copyFile(tmp,file,fs.constants.COPYFILE_EXCL);
      }
    }
    else await fs.rename(tmp,file);
  }finally{await fs.rm(tmp,{force:true});}
  if(await read(file)!==content)denied('File saved, verification failed. Check the result before retrying.');
  return {path:args.file_path,bytes:Buffer.byteLength(content),verified:true};
}

async function execute(run,revision,part){
  check(run,revision,part.toolName);
  return fileTool(run,revision,part.toolName,part.input);
}
module.exports={tools,execute,reason};
