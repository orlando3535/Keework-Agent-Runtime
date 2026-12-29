'use strict';
/*! Adapted from OpenClaw Foundation's attempt-steering-admission.ts (MIT).
 * https://github.com/openclaw/openclaw/blob/a3f9b1075c3ec656f64f1d6e2f1a0fd7cb00ecc4/src/agents/embedded-agent-runner/run/attempt-steering-admission.ts
 * See openclaw-LICENSE.txt. Keework owns the stream and ends the admission
 * directly on settlement. Only the three phases and cancellation are needed.
 */
function steeringAdmission(signal){
  const closure=new AbortController();
  let phase='accepting';
  function stop(){
    if(phase==='closed')return;
    phase='closed';
    closure.abort(signal.reason);
    signal.removeEventListener('abort',stop);
  }
  if(signal.aborted)stop();
  else signal.addEventListener('abort',stop,{once:true});
  return {
    closedSignal:closure.signal,stop,
    get closed(){return phase==='closed';},
    get accepting(){return phase==='accepting';},
    set accepting(value){
      if(phase!=='closed')phase=value?'accepting':'paused';
    }
  };
}
module.exports={steeringAdmission};
