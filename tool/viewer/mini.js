// Renders the design's own template with Preact: {{holes}}, <sc-for> and <sc-if>.
{
  const { h, render } = preact;
  const at = (path, s) => (path === 'true' ? true : path === 'false' ? false : path.split('.').reduce((o, k) => (o == null ? o : o[k]), s));
  const compile = (nodes) => {
    const fs = [...nodes].map(one).filter(Boolean);
    return (s) => fs.map((f) => f(s));
  };
  const bind = (v) => {
    const whole = /^\{\{\s*([^}]+?)\s*\}\}$/.exec(v);
    if (whole) return (s) => at(whole[1], s);
    if (!v.includes('{{')) return () => v;
    return (s) => v.replace(/\{\{\s*([^}]+?)\s*\}\}/g, (_, p) => at(p, s) ?? '');
  };
  function one(n) {
    if (n.nodeType === 3) {
      if (!n.data.trim() && n.data.includes('\n')) return null;
      const f = bind(n.data); return (s) => { const v = f(s); return typeof v === 'boolean' ? '' : v; };
    }
    if (n.nodeType !== 1) return null;
    const tag = n.localName, kids = compile(n.childNodes);
    if (tag === 'sc-if') { const f = bind(n.getAttribute('value')); return (s) => (f(s) ? kids(s) : null); }
    if (tag === 'sc-for') { const f = bind(n.getAttribute('list')), as = n.getAttribute('as'); return (s) => (f(s) || []).map((x, i) => h(preact.Fragment, { key: x && x.key !== undefined ? x.key : i }, kids({ ...s, [as]: x, $index: i }))); }
    const text = tag === 'input' && !['checkbox', 'file', 'radio'].includes(n.type);
    const props = [...n.attributes].filter((a) => !a.name.startsWith('hint-')).map((a) => [text && a.name === 'onchange' ? 'oninput' : a.name, bind(a.value)]);
    return (s) => { const p = {}; for (const [k, f] of props) p[k] = f(s); return h(n.namespaceURI.endsWith('svg') ? n.nodeName : tag, p, kids(s)); };
  }
  const body = compile(document.getElementById('tpl').content.childNodes);
  const night = matchMedia('(prefers-color-scheme: dark)');
  class Viewer extends Component { render() { return body(this.renderVals()); } }
  const draw = () => render(h(Viewer, { dark: night.matches, h: '100vh' }), document.getElementById('app'));
  night.addEventListener('change', draw); draw();
}
