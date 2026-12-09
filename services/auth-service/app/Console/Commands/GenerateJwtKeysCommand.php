<?php

declare(strict_types=1);

namespace App\Console\Commands;

use Illuminate\Console\Command;
use Illuminate\Support\Facades\File;

class GenerateJwtKeysCommand extends Command
{
    protected $signature = 'jwt:generate-keys {--force : Overwrite existing RSA key files}';

    protected $description = 'Generate a 2048-bit RSA keypair for RS256 JWT signing and verification';

    public function handle(): int
    {
        $privatePath = $this->resolvePath((string) config('jwt.private_key_path', 'storage/keys/private.pem'));
        $publicPath = $this->resolvePath((string) config('jwt.public_key_path', 'storage/keys/public.pem'));

        if (! $this->option('force') && (File::exists($privatePath) || File::exists($publicPath))) {
            $this->warn('JWT key files already exist. Use --force to overwrite them.');

            return self::SUCCESS;
        }

        $keyResource = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);

        if ($keyResource === false) {
            $this->error('Failed to generate 2048-bit RSA keypair via OpenSSL.');

            return self::FAILURE;
        }

        $privateKeyPem = '';
        if (! openssl_pkey_export($keyResource, $privateKeyPem)) {
            $this->error('Failed to export RSA private key.');

            return self::FAILURE;
        }

        $details = openssl_pkey_get_details($keyResource);
        if (! is_array($details) || ! isset($details['key']) || ! is_string($details['key'])) {
            $this->error('Failed to extract RSA public key.');

            return self::FAILURE;
        }

        $publicKeyPem = $details['key'];

        File::ensureDirectoryExists(dirname($privatePath), 0755);
        File::ensureDirectoryExists(dirname($publicPath), 0755);

        File::put($privatePath, $privateKeyPem);
        File::put($publicPath, $publicKeyPem);

        @chmod($privatePath, 0600);
        @chmod($publicPath, 0644);

        $this->info("RSA private key written to: {$privatePath}");
        $this->info("RSA public key written to: {$publicPath}");

        return self::SUCCESS;
    }

    private function resolvePath(string $path): string
    {
        return str_starts_with($path, DIRECTORY_SEPARATOR) ? $path : base_path($path);
    }
}
