'use strict';
/*! JavaScript adaptation of DeerFlow batch_dependencies (MIT).
 * https://github.com/bytedance/deer-flow/blob/288f311ed710fc68ca91f5f7945a3ed4d93c4895/backend/packages/harness/deerflow/subagents/batch_dependencies.py
 * See deerflow-LICENSE.txt. Uses Keework's Plan IDs, rejects duplicate edges,
 * and performs the topological check locally without starting Python.
 */
function batchDependencies(jobs){
  const keys=new Set(jobs.map(job=>job.id));
  if(new Set(jobs.map(job=>job.id.toLowerCase())).size!==jobs.length)return;
  const graph=new Map();
  for(const {id,dependsOn} of jobs){
    if(!Array.isArray(dependsOn)||dependsOn.length>=jobs.length||
       dependsOn.some(key=>!keys.has(key)||key===id)||new Set(dependsOn).size!==dependsOn.length)return;
    graph.set(id,[...dependsOn]);
  }
  const pending=new Set(keys);
  while(pending.size){
    const ready=[...pending].filter(id=>graph.get(id).every(key=>!pending.has(key)));
    if(!ready.length)return;
    for(const id of ready)pending.delete(id);
  }
  return graph;
}

// Explain the earliest unverified inputs, including diamonds in the graph.
// Only validated IDs leave this helper. No text or tool output enters policy.
function blockers(jobs){
  const byId=new Map(jobs.map(job=>[job.id,job]));
  function missing(id,seen,roots){
    if(seen.has(id))return;
    seen.add(id);
    const job=byId.get(id);
    if(job?.receipt?.status==='completed'&&job.receipt.result)return;
    if(!job||job.call||!job.dependsOn.length)roots.add(id);
    else for(const source of job.dependsOn)missing(source,seen,roots);
  }
  const rows=[];
  for(const job of jobs){
    if(job.call)continue;
    const seen=new Set(),roots=new Set();
    for(const id of job.dependsOn)missing(id,seen,roots);
    if(roots.size)rows.push({id:job.id,unverified:[...roots]});
  }
  return rows;
}
module.exports={batchDependencies,blockers};
