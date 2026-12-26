// Stands for a page with three.js, which is too large to be kept here.
const gl = document.getElementById("c").getContext("webgl2");
const shader = (type, text) => {
  const s = gl.createShader(type);
  gl.shaderSource(s, text);
  gl.compileShader(s);
  return s;
};
const program = gl.createProgram();
gl.attachShader(program, shader(gl.VERTEX_SHADER, `#version 300 es
uniform float turn;
void main() {
  float a = turn + float(gl_VertexID) * 2.0944;
  gl_Position = vec4(cos(a) * .8, sin(a) * .8, 0, 1);
}`));
gl.attachShader(program, shader(gl.FRAGMENT_SHADER, `#version 300 es
precision mediump float;
out vec4 color;
void main() { color = vec4(.1, .9, .3, 1); }`));
gl.linkProgram(program);
gl.useProgram(program);
const turn = gl.getUniformLocation(program, "turn");
function frame(t) {
  gl.clearColor(.9, .1, .1, 1);
  gl.clear(gl.COLOR_BUFFER_BIT);
  gl.uniform1f(turn, t / 500);
  gl.drawArrays(gl.TRIANGLES, 0, 3);
  requestAnimationFrame(frame);
}
requestAnimationFrame(frame);
if (!window.isSecureContext) throw new Error("not a secure context");
crypto.randomUUID();
localStorage.setItem("a", "b");
