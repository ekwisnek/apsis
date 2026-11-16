import './public.css';
import './theme';
import {informationLinks,mountFooter} from './footer';
mountFooter();
const page=informationLinks.find(([href])=>href===location.pathname)?.[0].slice(1)??'about',title=informationLinks.find(([href])=>href===location.pathname)?.[1]??'About';
document.title=`${title} · Apsis`;
for(const section of Array.from(document.querySelectorAll<HTMLElement>('[data-page]')))section.hidden=section.dataset.page!==page;
const nav=document.getElementById('information-nav')!;
for(const [href,label] of informationLinks){const link=document.createElement('a');link.href=href;link.textContent=label;if(href===location.pathname)link.setAttribute('aria-current','page');nav.append(link)}
