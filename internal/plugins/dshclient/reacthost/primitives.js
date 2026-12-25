// Native replacements for the framework's presentation primitives. React still
// owns component state; these exports only introduce native host nodes.
var React = require('react');
var h = React.createElement;
var own = Object.prototype.hasOwnProperty;
function copy(props, omitted) {
  var out = {};
  for (var key in props) if (own.call(props, key) && omitted.indexOf(key) < 0) out[key] = props[key];
  return out;
}
function unsupported(feature) {
  throw new Error('reacthost: unsupported ui-primitives feature: ' + feature);
}
function atom(name) {
  var Component = React.forwardRef(function(props, ref) {
    var next = copy(props || {}, []);
    next.ref = ref;
    return h('native:' + name, next, props && props.children);
  });
  Component.displayName = name;
  return Component;
}
var api = Object.create(null);
api.Button = React.forwardRef(function(props, ref) {
  props = props || {};
  var next = copy(props, ['icon', 'children']);
  next.ref = ref;
  if (next.variant === undefined) next.variant = 'ghost';
  if (next.size === undefined) next.size = 'md';
  if (next.type === undefined) next.type = 'button';
  return h('native:Button', next,
    props.icon == null ? null : h('native:ButtonIcon', null, props.icon), props.children);
});
api.Button.displayName = 'Button';
api.Tooltip = function(props) {
  // The passive hover/focus tooltip is supplied by MyGo. Functional overlay
  // options need the native overlay service rather than a silently inert stub.
  ['openOnClick', 'onlyWhenClipped', 'portal'].forEach(function(key) {
    if (props[key]) unsupported('Tooltip.' + key);
  });
  ['focusDelayMs', 'gap', 'align'].forEach(function(key) {
    if (props[key] !== undefined) unsupported('Tooltip.' + key);
  });
  if (typeof props.label === 'function') unsupported('Tooltip lazy label');
  return h('native:Tooltip', copy(props, ['children']), React.Children.only(props.children));
};
api.ShortcutKeys = function(props) {
  if (!Array.isArray(props.keys) || props.keys.some(function(key) { return typeof key !== 'string'; })) {
    throw new TypeError('reacthost: ShortcutKeys.keys must be a string array');
  }
  return h('native:ShortcutKeys', props);
};
api.Switch = function(props) {
  return h('native:Switch', {
    checked: props.checked, label: props.label, disabled: !!props.disabled,
    title: props.title, className: props.className, autoFocus: props.autoFocus,
    'aria-describedby': props.describedBy,
    onChange: function(event) { props.onChange(event.target.checked); }
  });
};
api.Checkbox = function(props) {
  return h('native:Checkbox', {
    checked: props.checked, label: props.label, disabled: !!props.disabled,
    title: props.title, className: props.className,
    'data-modal-autofocus': props.modalAutofocus || undefined,
    onChange: function(event) { props.onChange(event.target.checked); }
  });
};
api.Input = React.forwardRef(function(props, ref) {
  var next = copy(props, ['icon', 'className', 'children']);
  // The ref names the input itself, as the official Input's forwardRef does,
  // not the frame around it.
  next.ref = ref;
  return h('native:InputWrap', { className: props.className, disabled: props.disabled },
    props.icon == null ? null : h('native:ButtonIcon', null, props.icon),
    h('native:Input', next));
});
api.Input.displayName = 'Input';
// A closed menu still owns its trigger. An open menu requires native overlay
// anchoring, focus, dismissal and nested selection, which are separate work.
api.Menu = function(props) {
  if (props.open || props.exiting) unsupported('Menu open overlay');
  return props.anchor || null;
};
api.MenuSurface = function() { return unsupported('MenuSurface overlay'); };
api.MenuItemButton = function() { return unsupported('MenuItemButton selection'); };
api.MENU_TRANSITION_MS = Object.freeze({ enter: 40, dismiss: 80, replace: 10, prepare: 20 });
['closeTopModal', 'focusWithoutRing', 'observeComposition'].forEach(function(name) {
  api[name] = function() { return unsupported(name); };
});
// Preserve non-component constants used while modules are being evaluated.
api.modalSelector = '[data-modal-layer]';
Object.defineProperty(api, '__esModule', { value: true });
module.exports = new Proxy(api, {
  get: function(target, key) {
    if (typeof key !== 'string' || own.call(target, key)) return target[key];
    if (key === 'then' || key === 'default') return undefined;
    var match = /^Icon(.+)(Regular|Medium)$/.exec(key);
    if (match) {
      var name = match[1].replace(/([A-Z]+)([A-Z][a-z])/g, '$1-$2')
        .replace(/([a-z0-9])([A-Z])/g, '$1-$2').toLowerCase() + '-' + match[2].toLowerCase();
      if (!__hasNativeIcon(name)) return unsupported('icon ' + key + ' (' + name + ')');
      var Icon = function(props) {
        props = props || {};
        var next = copy(props, []);
        next.name = name;
        next['aria-hidden'] = true;
        return h('native:Icon', next);
      };
      Icon.displayName = key;
      target[key] = Icon;
      return Icon;
    }
    return unsupported('export ' + key);
  }
});
