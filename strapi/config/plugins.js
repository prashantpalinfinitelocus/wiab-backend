// Uploads go to Google Cloud Storage whenever GCS_BUCKET_NAME is set, so no content lives on the container's disk
// (Cloud Run's disk is lost on every deploy). With it unset, Strapi keeps its local provider, which suits `docker compose` on a laptop.
//
// On Cloud Run leave GCS_SERVICE_ACCOUNT empty: the provider then uses the service account the service runs as, so no key file
// is stored anywhere. Elsewhere, GCS_SERVICE_ACCOUNT is the service account JSON, base64 encoded.
module.exports = ({ env }) => {
  const bucket = env('GCS_BUCKET_NAME', '');
  const key = env('GCS_SERVICE_ACCOUNT', '');
  const config = {
    'users-permissions': { config: { jwtSecret: env('JWT_SECRET') } },
  };
  if (bucket) {
    config.upload = {
      config: {
        provider: '@strapi-community/strapi-provider-upload-google-cloud-storage',
        providerOptions: {
          bucketName: bucket,
          basePath: env('GCS_BASE_PATH', ''),
          publicFiles: env.bool('GCS_PUBLIC_FILES', true),
          uniform: env.bool('GCS_UNIFORM_ACCESS', true),
          ...(key ? { serviceAccount: JSON.parse(Buffer.from(key, 'base64').toString('utf8')) } : {}),
        },
        sizeLimit: 50 * 1024 * 1024,
      },
    };
  }
  return config;
};
