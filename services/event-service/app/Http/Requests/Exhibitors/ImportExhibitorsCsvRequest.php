<?php

declare(strict_types=1);

namespace App\Http\Requests\Exhibitors;

use Illuminate\Foundation\Http\FormRequest;

class ImportExhibitorsCsvRequest extends FormRequest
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
            'file' => ['required', 'file', 'mimes:csv,txt', 'max:2048'],
        ];
    }
}
