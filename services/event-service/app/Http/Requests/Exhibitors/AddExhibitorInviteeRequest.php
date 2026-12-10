<?php

declare(strict_types=1);

namespace App\Http\Requests\Exhibitors;

use Illuminate\Foundation\Http\FormRequest;

class AddExhibitorInviteeRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    protected function prepareForValidation(): void
    {
        $merged = [];

        if (is_string($this->input('email'))) {
            $merged['email'] = strtolower(trim($this->input('email')));
        }

        if (! $this->has('full_name') && is_string($this->input('name'))) {
            $merged['full_name'] = trim($this->input('name'));
        }

        if (! $this->has('company_name') && $this->has('company')) {
            $company = $this->input('company');
            $merged['company_name'] = is_string($company) ? trim($company) : $company;
        }

        if ($merged !== []) {
            $this->merge($merged);
        }
    }

    /**
     * @return array<string, mixed>
     */
    public function rules(): array
    {
        return [
            'full_name' => ['required', 'string', 'max:255'],
            'email' => ['required', 'string', 'email:rfc', 'max:255'],
            'company_name' => ['sometimes', 'nullable', 'string', 'max:255'],
            'title' => ['sometimes', 'nullable', 'string', 'max:255'],
        ];
    }
}
