'use strict';

// WIAB's CMS is, for now, the media library: the site's images, audio and video live here and the frontend loads them from
// Strapi's URLs. There are no content types yet.

async function ensureAdmin(strapi) {
  const email = process.env.CMS_ADMIN_EMAIL;
  const password = process.env.CMS_ADMIN_PASSWORD;
  if (!email || !password) return;
  const existing = await strapi.db.query('admin::user').findOne({ where: { email } });
  if (existing) return;
  const role = await strapi.admin.services.role.getSuperAdmin();
  await strapi.admin.services.user.create({
    email, firstname: 'WIAB', lastname: 'Admin', password, isActive: true, roles: [role.id],
  });
  strapi.log.info(`Created CMS admin ${email}`);
}

// Design files go in as they are: no recompression, no extra thumbnail/small/medium/large copies, no rotation. The frontend
// asks Next.js for the size it needs.
async function keepOriginals(strapi) {
  const upload = strapi.plugin('upload').service('upload');
  const settings = (await upload.getSettings()) || {};
  if (settings.sizeOptimization === false && settings.responsiveDimensions === false && settings.autoOrientation === false) return;
  await upload.setSettings({ ...settings, sizeOptimization: false, responsiveDimensions: false, autoOrientation: false });
}

module.exports = {
  register() {},
  async bootstrap({ strapi }) {
    await ensureAdmin(strapi);
    await keepOriginals(strapi);
  },
};
