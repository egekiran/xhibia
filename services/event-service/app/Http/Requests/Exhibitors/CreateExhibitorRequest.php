<?php

declare(strict_types=1);

namespace App\Http\Requests\Exhibitors;

use App\Enums\ExhibitorStatus;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;

class CreateExhibitorRequest extends FormRequest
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
            'owner_user_id' => ['sometimes', 'nullable', 'uuid'],
            'company_name' => ['required', 'string', 'max:255'],
            'booth_number' => ['sometimes', 'nullable', 'string', 'max:50'],
            'description' => ['sometimes', 'nullable', 'string'],
            'website' => ['sometimes', 'nullable', 'url', 'max:255'],
            'status' => ['sometimes', 'string', Rule::enum(ExhibitorStatus::class)],
            'staff_quota' => ['sometimes', 'integer', 'min:0', 'max:10000'],
            'invitee_quota' => ['sometimes', 'integer', 'min:0', 'max:10000'],
        ];
    }
}
