// Installed in the 0.1.76 web module. Keep its modal, permission warnings,
// grant mutation and cache invalidation shared with the existing folder panel.
function Jtn({onClose}) {
  mT(true);
  const {jsx, jsxs} = a;
  const {data: home, error: homeError} = Qtn();
  const {grantPath} = jLe();
  const [value, setValue] = f.useState('');
  const [mode, setMode] = f.useState('ro');
  const [choosing, setChoosing] = f.useState(false);
  const [error, setError] = f.useState('');
  const busy = choosing || grantPath.isPending;
  const folder = value.replace(/\/+$/, '');
  const invalid = !value ? '' : !value.startsWith('/') || /[\x00-\x1f]|\/\.{1,2}(\/|$)/.test(value)
    ? 'Enter a full folder path, starting with /.'
    : !folder || folder === home ? 'Choose a project folder inside this location.' : '';
  const denial = grantPath.error?.message;
  const message = invalid || error || homeError?.message || (denial === 'Directory could not be accessed.'
    ? 'Check that the folder exists and macOS allows access. Choose a project folder outside protected system locations.'
    : denial);

  function select(path) {
    setValue(path);
    setError('');
    grantPath.reset();
    setMode('ro');
  }
  async function choose() {
    if (busy) return;
    setChoosing(true);
    setError('');
    try {
      const {path} = await Ot('/preferences/choose-folder', {});
      if (path) select(path);
    } catch (err) {
      setError(err.message || 'Paste the full folder path below.');
    } finally {
      setChoosing(false);
    }
  }
  const canGrant = !!folder && !!home && !invalid && !busy;
  function confirm() {
    if (canGrant) grantPath.mutate({path: folder, mode}, {onSuccess: onClose});
  }
  function permission(id, label) {
    return jsxs('label', {className: 'flex items-center gap-1.5', children: [
      jsx('input', {type: 'radio', name: 'grant-mode', checked: mode === id, disabled: busy,
        onChange: () => { setMode(id); grantPath.reset(); }}), label,
    ]});
  }
  Eh('win', 'keydown', event => { if (event.key === 'Escape' && !busy) onClose(); });
  const dialog = jsx('div', {
    role: 'dialog', 'aria-modal': true, 'aria-label': 'Grant folder access',
    className: 'fixed inset-0 z-modal flex items-center justify-center bg-[rgb(0_0_0/0.4)] p-3',
    onClick: event => { if (event.target === event.currentTarget && !busy) onClose(); },
    children: jsxs('div', {
      className: 'w-full max-w-[560px] overflow-y-auto rounded-lg bg-bg-000 border border-border-300 shadow-xl',
      style: {maxHeight: '100%'}, children: [
        jsxs('div', {className: 'px-4 py-3 flex flex-col gap-3', children: [
          jsxs('div', {className: 'flex flex-wrap items-center justify-between gap-2', children: [
            jsx('label', {htmlFor: 'grant-folder-path', className: 'text-sm font-medium text-text-000',
              children: 'Grant folder access'}),
            jsx(ht, {variant: 'secondary', onClick: choose, disabled: busy, busy: choosing,
              children: 'Choose folder…'}),
          ]}),
          jsx('textarea', {id: 'grant-folder-path', rows: 2, autoComplete: 'off', spellCheck: false,
            className: 'w-full rounded border border-border-300 text-sm text-text-100 bg-bg-000 px-3 py-2',
            style: {overflowWrap: 'anywhere', resize: 'vertical', fieldSizing: 'content', maxHeight: '25vh'},
            value, title: value, placeholder: 'Paste a full path, e.g. /Volumes/Data/Project',
            'aria-invalid': !!invalid, 'aria-describedby': message ? 'grant-folder-error' : undefined,
            disabled: busy, onChange: event => select(event.target.value)}),
          message && jsx('div', {id: 'grant-folder-error', role: 'alert', className: 'text-xs text-danger-000', children: message}),
          jsxs('div', {className: 'flex items-center gap-3 text-sm text-text-100', children: [
            permission('ro', 'Read-only'), permission('rw', 'Read & write'),
          ]}),
          jsxs('div', {role: 'region', 'aria-label': 'What Claude can do in this folder',
            className: 'text-xs text-text-200', children: [
              jsxs('p', {'data-testid': 'grant-read-effect', className: 'm-0', children: ['Claude can then ', kO]}),
              mode === 'rw' && jsx('p', {'data-testid': 'grant-write-effect', className: 'm-0 mt-1', children: sX}),
            ]}),
        ]}),
        jsxs('div', {className: 'flex items-center justify-end gap-2 px-4 py-3 border-t border-border-300', children: [
          jsx(ht, {variant: 'secondary', onClick: onClose, disabled: busy, children: 'Cancel'}),
          jsx(ht, {variant: 'primary', onClick: confirm, disabled: !canGrant,
            busy: grantPath.isPending, children: 'Grant this folder'}),
        ]}),
      ],
    }),
  });
  return Vi(jsx(Wa, {className: 'contents', children: dialog}));
}
