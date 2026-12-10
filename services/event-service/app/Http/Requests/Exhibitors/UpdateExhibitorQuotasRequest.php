<?php

declare(strict_types=1);

namespace App\Http\Requests\Exhibitors;

use Illuminate\Foundation\Http\FormRequest;

class UpdateExhibitorQuotasRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, mixed>
     */
    public function rules(): array
    {
        return [
            'staff_quota' => ['sometimes', 'integer', 'min:0', 'max:10000'],
            'invitee_quota' => ['sometimes', 'integer', 'min:0', 'max:10000'],
        ];
    }
}
