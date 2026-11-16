import {mountFooter} from './footer';
mountFooter();
import './theme';
import {setupAccounts} from './accounts';
void setupAccounts();
// Catch module-loading failures too, so startup cannot leave a permanent loading message.
import('./main').catch((error:unknown)=>{
 const notice=document.getElementById('notice');
 if(notice)notice.textContent=`Could not start Apsis: ${error instanceof Error?error.message:String(error)}`;
 console.error(error);
});
