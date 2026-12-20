// The load balancer routes /strapi/* to this service without rewriting the path, so drop that prefix before Strapi routes the
// request. It only acts when PUBLIC_URL carries a path (e.g. https://host/strapi); with a bare host (dev) it does nothing, and
// direct calls to the service (the backend and frontend use its own URL) are untouched.
module.exports = (_config, { strapi }) => {
  const prefix = pathOf(strapi.config.get('server.url', ''));
  return async (ctx, next) => {
    if (prefix && (ctx.path === prefix || ctx.path.startsWith(prefix + '/'))) {
      ctx.url = ctx.url.slice(prefix.length) || '/';
    }
    return next();
  };
};

function pathOf(url) {
  try {
    return new URL(url).pathname.replace(/\/+$/, '');
  } catch {
    return '';
  }
}
