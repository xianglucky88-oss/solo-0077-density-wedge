// /grading.html 的引导：CSP 禁止内联脚本，故用外部经典脚本挂载查看器。
(function () {
  const root = document.getElementById('grading-root');
  if (root && window.Grading) window.Grading.mount(root, { standalone: true });
})();
