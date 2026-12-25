/* A sandbox-owned DSH Client bundle. It exercises the public bundle/slot
 * boundary; it is not an upstream or third-party plugin compatibility claim. */
window.__ModuleLoader__.load({
  id: 'mygo-plugin-sandbox-demo',
  factory(require) {
    const React = require('react');
    const P = require('@deepseek-ai/dsh-client-ui-primitives/client');
    const h = React.createElement;
    function Demo() {
      const [name, setName] = React.useState('原生插件');
      const [enabled, setEnabled] = React.useState(true);
      const [confirm, setConfirm] = React.useState(false);
      const [count, setCount] = React.useState(0);
      const [result, setResult] = React.useState('修改名称和开关，再点“应用选项”。');
      return h('div', {className: 'sandbox-stack'},
        h('div', {className: 'sandbox-title'}, '插件里的交互控件'),
        h('div', {className: 'sandbox-body'}, '这里的状态由插件的 React 代码维护，画面由 MyGo 控件绘制。'),
        h('div', {className: 'sandbox-note'}, '回复名称'),
        h(P.Input, {label: '回复名称', value: name, placeholder: '输入一个名称', onChange: event => setName(event.target.value)}),
        h(P.Switch, {label: '显示回复中的操作', checked: enabled, onChange: setEnabled}),
        h(P.Checkbox, {label: '执行前再次确认', checked: confirm, onChange: setConfirm}),
        h('div', {className: 'sandbox-row'},
          h(P.Button, {variant: 'primary', onClick: () => {setCount(count + 1); setResult((name || '未命名回复') + ' · 操作' + (enabled ? '开启' : '关闭') + ' · ' + (confirm ? '需要确认' : '直接执行'));}}, '应用选项'),
          h(P.Button, {onClick: () => {setName('原生插件'); setEnabled(true); setConfirm(false); setCount(0); setResult('已恢复初始选项。');}}, '重置'),
          h('div', {className: 'sandbox-note'}, '已应用 ' + count + ' 次')),
        h('div', {className: 'sandbox-result'}, result));
    }
    return {
      inject: ['slots'],
      apply(ctx) {
        ctx.effect(() => ctx.slots.inject('conversation.composer.dock', () =>
          ctx.slots.register({name: 'conversation.composer.dock', id: 'sandbox-demo'}, Demo)));
      }
    };
  }
});
