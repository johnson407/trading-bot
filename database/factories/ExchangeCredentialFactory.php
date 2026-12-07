<?php

namespace Database\Factories;

use App\Models\ExchangeCredential;
use App\Models\User;
use Illuminate\Database\Eloquent\Factories\Factory;

class ExchangeCredentialFactory extends Factory
{
    protected $model = ExchangeCredential::class;

    public function definition(): array
    {
        return [
            'user_id' => User::factory(),
            'exchange' => 'binance',
            'label' => fake()->unique()->bothify('Credential-####-????'),
            'api_key' => 'test-api-key-'.fake()->uuid(),
            'api_secret' => 'test-api-secret-'.fake()->uuid(),
            'passphrase' => null,
            'testnet' => true,
            'revoked_at' => null,
        ];
    }

    public function real(): static
    {
        return $this->state(fn (): array => [
            'testnet' => false,
            'label' => fake()->unique()->bothify('Real-####-????'),
        ]);
    }

    public function testnet(): static
    {
        return $this->state(fn (): array => [
            'testnet' => true,
            'label' => fake()->unique()->bothify('Testnet-####-????'),
        ]);
    }

    public function revoked(): static
    {
        return $this->state(fn (): array => [
            'api_key' => '',
            'api_secret' => '',
            'passphrase' => null,
            'revoked_at' => now(),
        ]);
    }
}
