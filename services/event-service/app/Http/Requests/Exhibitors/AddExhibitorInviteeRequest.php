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
        if (is_string($this->input('email'))) {
            $this->merge([
                'email' => strtolower(trim($this->input('email'))),
            ]);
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
        ];
    }
}
