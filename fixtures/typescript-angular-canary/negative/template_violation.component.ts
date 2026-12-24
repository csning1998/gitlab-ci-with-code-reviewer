import { Component } from '@angular/core';

@Component({
    selector: 'app-template-violation',
    standalone: true,
    template: '<span>{{ missingProp }}</span>',
})
export class TemplateViolationComponent {
    readonly label = 'canary';
}
